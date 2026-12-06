package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"typetype.dev/server/internal/auth"
	"typetype.dev/server/internal/httpx"
)

const (
	presenceRead = "presence:read"
	historyRead  = "history:read"
)

// Only a hash of the one-time token is stored. History access is a separate,
// owner-controlled grant; an existing key never acquires it during migration.
func presenceHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

type presenceKey struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	TokenPrefix string   `json:"tokenPrefix"`
	Scope       string   `json:"scope"` // Legacy clients expect this base scope.
	Scopes      []string `json:"scopes"`
	CreatedAt   int64    `json:"createdAt"`
	LastUsedAt  *int64   `json:"lastUsedAt"`
}

func presenceScopes(history bool) []string {
	scopes := []string{presenceRead}
	if history {
		scopes = append(scopes, historyRead)
	}
	return scopes
}

func parsePresenceScopes(scopes []string) (history, valid bool) {
	if scopes == nil {
		return false, true
	}
	presence := false
	for _, scope := range scopes {
		switch scope {
		case presenceRead:
			presence = true
		case historyRead:
			history = true
		default:
			return false, false
		}
	}
	return history, presence
}

func (s *Server) presenceAuthed(scope string, next func(http.ResponseWriter, *http.Request, string, bool)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		noStore(w)
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		token = strings.TrimSpace(token)
		if !ok || !strings.HasPrefix(token, "ttp1_") || len(token) != 48 {
			plain(w, r, http.StatusUnauthorized, "Invalid presence token")
			return
		}
		var user string
		var history bool
		err := s.DB.QueryRow(r.Context(), `UPDATE presence_keys k SET last_used_at = $2 FROM users u
WHERE k.token_hash = $1 AND u.id = k.user_id AND NOT u.suspended RETURNING k.user_id, k.history_read`, presenceHash(token), time.Now().UnixMilli()).Scan(&user, &history)
		if isNoRows(err) {
			plain(w, r, http.StatusUnauthorized, "Invalid presence token")
			return
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if scope == historyRead && !history {
			httpx.Error(w, r, http.StatusForbidden, "This key has no history:read grant. The account owner must explicitly enable it.", "presence_scope_required")
			return
		}
		next(w, r, user, history)
	}
}

func (s *Server) presenceInstanceID(r *http.Request) (string, error) {
	var id string
	err := s.DB.QueryRow(r.Context(), "SELECT instance_id FROM go_instance_identity WHERE id = 1").Scan(&id)
	return id, err
}

func (s *Server) presenceRoutes(rt *Router) {
	rt.Handle("POST", "/presence/keys", s.authed(func(w http.ResponseWriter, r *http.Request, user string) {
		noStore(w)
		if strings.HasPrefix(user, "guest:") {
			plain(w, r, http.StatusForbidden, "Guests cannot create presence keys")
			return
		}
		var req struct {
			Name   *string  `json:"name"`
			Scopes []string `json:"scopes"`
		}
		if !decodeOr(w, r, &req, "Invalid request body") {
			return
		}
		name := ""
		if req.Name != nil {
			name = strings.TrimSpace(*req.Name)
		}
		if name == "" || len([]rune(name)) > 50 {
			plain(w, r, http.StatusBadRequest, "Presence key name must contain 1 to 50 characters")
			return
		}
		history, valid := parsePresenceScopes(req.Scopes)
		if !valid {
			plain(w, r, http.StatusBadRequest, "Scopes must include presence:read and may include history:read")
			return
		}
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			s.fail(w, r, err)
			return
		}
		token := "ttp1_" + base64.RawURLEncoding.EncodeToString(raw)
		k := presenceKey{ID: auth.UUID(), Name: name, TokenPrefix: token[:11], Scope: presenceRead, Scopes: presenceScopes(history), CreatedAt: time.Now().UnixMilli()}
		limited := false
		err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
			// Serialize the per-account limit, including concurrent creation requests.
			var owner string
			if err := tx.QueryRow(r.Context(), "SELECT id FROM users WHERE id = $1 FOR UPDATE", user).Scan(&owner); err != nil {
				return err
			}
			var count int
			if err := tx.QueryRow(r.Context(), "SELECT count(*) FROM presence_keys WHERE user_id = $1", user).Scan(&count); err != nil {
				return err
			}
			if count >= 10 {
				limited = true
				return nil
			}
			_, err := tx.Exec(r.Context(), `INSERT INTO presence_keys (id, user_id, name, token_prefix, token_hash, created_at, history_read) VALUES ($1, $2, $3, $4, $5, $6, $7)`, k.ID, user, k.Name, k.TokenPrefix, presenceHash(token), k.CreatedAt, history)
			return err
		})
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if limited {
			httpx.Error(w, r, http.StatusConflict, "Presence key limit reached", "presence_key_limit")
			return
		}
		httpx.JSON(w, http.StatusCreated, map[string]any{"key": k, "token": token})
	}))
	rt.Handle("GET", "/presence/keys", s.authed(func(w http.ResponseWriter, r *http.Request, user string) {
		noStore(w)
		if strings.HasPrefix(user, "guest:") {
			plain(w, r, http.StatusForbidden, "Guests cannot own presence keys")
			return
		}
		rows, err := s.DB.Query(r.Context(), "SELECT id, name, token_prefix, created_at, last_used_at, history_read FROM presence_keys WHERE user_id = $1 ORDER BY created_at, id", user)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		defer rows.Close()
		out := []presenceKey{}
		for rows.Next() {
			k := presenceKey{Scope: presenceRead}
			var history bool
			if err := rows.Scan(&k.ID, &k.Name, &k.TokenPrefix, &k.CreatedAt, &k.LastUsedAt, &history); err != nil {
				s.fail(w, r, err)
				return
			}
			k.Scopes = presenceScopes(history)
			out = append(out, k)
		}
		if err := rows.Err(); err != nil {
			s.fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, out)
	}))
	rt.Handle("PUT", "/presence/keys/{id}", s.authed(func(w http.ResponseWriter, r *http.Request, user string) {
		noStore(w)
		if strings.HasPrefix(user, "guest:") {
			plain(w, r, http.StatusForbidden, "Guests cannot own presence keys")
			return
		}
		var req struct {
			Scopes []string `json:"scopes"`
		}
		if !decodeOr(w, r, &req, "Invalid request body") {
			return
		}
		history, valid := parsePresenceScopes(req.Scopes)
		if req.Scopes == nil || !valid {
			plain(w, r, http.StatusBadRequest, "Explicit scopes are required: presence:read and optionally history:read")
			return
		}
		k := presenceKey{Scope: presenceRead, Scopes: presenceScopes(history)}
		err := s.DB.QueryRow(r.Context(), `UPDATE presence_keys SET history_read = $3 WHERE id = $1 AND user_id = $2
RETURNING id, name, token_prefix, created_at, last_used_at`, r.PathValue("id"), user, history).Scan(&k.ID, &k.Name, &k.TokenPrefix, &k.CreatedAt, &k.LastUsedAt)
		if isNoRows(err) {
			plain(w, r, http.StatusNotFound, "Presence key not found")
			return
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, k)
	}))
	rt.Handle("DELETE", "/presence/keys/{id}", s.authed(func(w http.ResponseWriter, r *http.Request, user string) {
		noStore(w)
		tag, err := s.DB.Exec(r.Context(), "DELETE FROM presence_keys WHERE id = $1 AND user_id = $2", r.PathValue("id"), user)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if tag.RowsAffected() == 0 {
			plain(w, r, http.StatusNotFound, "Presence key not found")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	rt.Handle("GET", "/presence/identity", s.presenceAuthed(presenceRead, func(w http.ResponseWriter, r *http.Request, user string, history bool) {
		id, err := s.presenceInstanceID(r)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"instanceId": id, "accountId": user, "scopes": presenceScopes(history)})
	}))
	rt.Handle("GET", "/presence/now-playing", s.presenceAuthed(presenceRead, func(w http.ResponseWriter, r *http.Request, user string, history bool) {
		id, err := s.presenceInstanceID(r)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		now := time.Now().UnixMilli()
		s.activity.mu.Lock()
		np, playing := s.activity.presence[user]
		s.activity.mu.Unlock()
		var current *nowPlaying
		if playing && now-np.UpdatedAt <= presenceTTL.Milliseconds() {
			if err := s.fillPresenceChannel(r, user, &np); err != nil {
				s.fail(w, r, err)
				return
			}
			current = &np
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"active": current != nil, "nowPlaying": current, "retryAfterMs": 15000, "serverTimeMs": now, "instanceId": id, "accountId": user})
	}))
	rt.Handle("GET", "/presence/history", s.presenceAuthed(historyRead, s.presenceHistory))
}
