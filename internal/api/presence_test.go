package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"typetype.dev/server/internal/auth"
	"typetype.dev/server/internal/db"
	"typetype.dev/server/internal/store"
)

// Each test gets a throwaway database. Never point TEST_DATABASE_URL at user data.
func presenceTestDB(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := "presence_test_" + strings.ReplaceAll(auth.UUID(), "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		admin.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		admin.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)")
		admin.Close(context.Background())
	})
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	pool, err := db.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool, u.String()
}

func presenceTestServer(t *testing.T, pool *pgxpool.Pool, log *slog.Logger) (*Server, *Router) {
	t.Helper()
	s := &Server{DB: pool, Auth: auth.NewService(pool, "synthetic-presence-jwt-secret", auth.SessionConfigFromEnv()), Admin: store.NewAdmin(pool), Log: log, activity: newActivity()}
	rt := NewRouter()
	s.presenceRoutes(rt)
	s.sessionRoutes(rt)
	s.historyRoutes(rt)
	return s, rt
}

func presenceTestAccount(t *testing.T, s *Server, name string) (string, string) {
	t.Helper()
	tokens, err := s.Auth.Register(context.Background(), name+"@example.test", "synthetic-account-password", name)
	if err != nil {
		t.Fatal(err)
	}
	id, ok, err := s.Auth.Verify(context.Background(), tokens.Access)
	if err != nil || !ok {
		t.Fatal("test account could not sign in")
	}
	return id, tokens.Access
}

func presenceCall(rt http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	rt.ServeHTTP(w, r)
	return w
}

func presenceWant(t *testing.T, w *httptest.ResponseRecorder, status int) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status %d, want %d: %s", w.Code, status, w.Body.String())
	}
}

func presenceCreateKey(t *testing.T, rt *Router, access, body string) (presenceKey, string) {
	t.Helper()
	w := presenceCall(rt, "POST", "/presence/keys", access, body)
	presenceWant(t, w, http.StatusCreated)
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("one-time token is cacheable")
	}
	var result struct {
		Key   presenceKey `json:"key"`
		Token string      `json:"token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result.Key, result.Token
}

func TestPresenceIdentityScopesAndRevocation(t *testing.T) {
	pool, dsn := presenceTestDB(t)
	var logs bytes.Buffer
	s, rt := presenceTestServer(t, pool, slog.New(slog.NewTextHandler(&logs, nil)))
	owner, access := presenceTestAccount(t, s, "owner")
	_, other := presenceTestAccount(t, s, "other")
	key, token := presenceCreateKey(t, rt, access, `{"name":"Companion"}`)
	if len(key.Scopes) != 1 || key.Scopes[0] != presenceRead || key.Scope != presenceRead {
		t.Fatal("history granted by default")
	}
	identity := func(token string) map[string]any {
		t.Helper()
		w := presenceCall(rt, "GET", "/api/presence/identity", token, "")
		presenceWant(t, w, 200)
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("identity is cacheable")
		}
		var result map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	first := identity(token)
	if first["accountId"] != owner || first["instanceId"] == "" || first["instanceId"] == "typetype" {
		t.Fatal("unstable identity")
	}
	presenceWant(t, presenceCall(rt, "GET", "/presence/history", token, ""), 403)
	// A read-only token cannot elevate itself or call JWT-only write/read APIs.
	for _, req := range [][3]string{{"PUT", "/presence/keys/" + key.ID, `{"scopes":["presence:read","history:read"]}`}, {"POST", "/presence/keys", `{"name":"evil"}`}, {"GET", "/history", ""}, {"DELETE", "/history", ""}, {"POST", "/sessions/playback/start", `{}`}} {
		presenceWant(t, presenceCall(rt, req[0], req[1], token, req[2]), 401)
	}
	for _, method := range []string{"PUT", "DELETE"} {
		presenceWant(t, presenceCall(rt, method, "/presence/keys/"+key.ID, other, `{"scopes":["presence:read","history:read"]}`), 404)
	}
	for _, body := range []string{`{}`, `{"scopes":[]}`, `{"scopes":["history:read"]}`, `{"scopes":["presence:read","admin"]}`} {
		presenceWant(t, presenceCall(rt, "PUT", "/presence/keys/"+key.ID, access, body), 400)
	}
	presenceWant(t, presenceCall(rt, "PUT", "/presence/keys/"+key.ID, access, `{"scopes":["presence:read","history:read"]}`), 200)
	presenceWant(t, presenceCall(rt, "GET", "/presence/history", token, ""), 200)
	rotated, rotatedToken := presenceCreateKey(t, rt, access, `{"name":"Rotated"}`)
	second := identity(rotatedToken)
	if first["accountId"] != second["accountId"] || first["instanceId"] != second["instanceId"] {
		t.Fatal("key rotation changed identity")
	}
	presenceWant(t, presenceCall(rt, "GET", "/presence/history", rotatedToken, ""), 403)
	// A fresh pool/server keeps the database identity and the explicit grant.
	reopened, err := db.Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	_, restarted := presenceTestServer(t, reopened, slog.New(slog.DiscardHandler))
	w := presenceCall(restarted, "GET", "/presence/identity", token, "")
	presenceWant(t, w, 200)
	var after map[string]any
	json.Unmarshal(w.Body.Bytes(), &after)
	if first["instanceId"] != after["instanceId"] {
		t.Fatal("restart changed identity")
	}
	presenceWant(t, presenceCall(restarted, "GET", "/presence/history", token, ""), 200)
	presenceWant(t, presenceCall(rt, "PUT", "/presence/keys/"+key.ID, access, `{"scopes":["presence:read"]}`), 200)
	presenceWant(t, presenceCall(restarted, "GET", "/presence/history", token, ""), 403)
	// Owners may also opt in at creation. Key lists never return token material.
	presenceCreateKey(t, rt, access, `{"name":"History export","scopes":["presence:read","history:read"]}`)
	w = presenceCall(rt, "GET", "/presence/keys", access, "")
	presenceWant(t, w, 200)
	if strings.Contains(w.Body.String(), token) || strings.Contains(w.Body.String(), rotatedToken) {
		t.Fatal("key list disclosed a token")
	}
	presenceWant(t, presenceCall(rt, "POST", "/presence/keys", s.Auth.Guest(), `{"name":"guest"}`), 403)
	presenceWant(t, presenceCall(rt, "GET", "/presence/identity", access, ""), 401)
	presenceWant(t, presenceCall(rt, "GET", "/presence/identity", "ttp1_invalid", ""), 401)
	presenceWant(t, presenceCall(rt, "GET", "/presence/identity", "", ""), 401)
	presenceWant(t, presenceCall(rt, "DELETE", "/presence/keys/"+rotated.ID, access, ""), 204)
	presenceWant(t, presenceCall(rt, "GET", "/presence/identity", rotatedToken, ""), 401)
	if _, err := pool.Exec(context.Background(), "UPDATE users SET suspended = TRUE WHERE id = $1", owner); err != nil {
		t.Fatal(err)
	}
	presenceWant(t, presenceCall(rt, "GET", "/presence/identity", token, ""), 401)
	if strings.Contains(logs.String(), token) || strings.Contains(logs.String(), access) {
		t.Fatal("credential in logs")
	}
}

func TestPresenceHistoryPaginationIsolationAndProgress(t *testing.T) {
	pool, _ := presenceTestDB(t)
	s, rt := presenceTestServer(t, pool, slog.New(slog.DiscardHandler))
	owner, access := presenceTestAccount(t, s, "history-owner")
	other, otherAccess := presenceTestAccount(t, s, "history-other")
	_, token := presenceCreateKey(t, rt, access, `{"name":"Exporter","scopes":["presence:read","history:read"]}`)
	_, otherToken := presenceCreateKey(t, rt, otherAccess, `{"name":"Other exporter","scopes":["presence:read","history:read"]}`)
	ctx := context.Background()
	at := time.Now().Add(-time.Hour).UnixMilli()
	channel := "https://www.youtube.com/channel/UCabcdefghijklmnopqrstuv"
	insert := func(user, id string, watched int64) {
		t.Helper()
		_, err := pool.Exec(ctx, `INSERT INTO history (id,user_id,url,title,thumbnail,channel_name,channel_url,duration,progress,watched_at) VALUES ($1,$2,$3,'Synthetic title','','Same name',$4,120,5,$5)`, id, user, "https://video.example/"+id, channel, watched)
		if err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 7; i++ {
		insert(owner, fmt.Sprintf("record-%02d", i), at)
	}
	insert(other, "other-account", at)
	if _, err := pool.Exec(ctx, "INSERT INTO progress (user_id,video_url,position,updated_at) VALUES ($1,'https://video.example/record-06',15000,$2)", owner, at); err != nil {
		t.Fatal(err)
	}
	cursor := ""
	seen := map[string]bool{}
	pages := 0
	for {
		w := presenceCall(rt, "GET", "/presence/history?limit=2&cursor="+url.QueryEscape(cursor), token, "")
		presenceWant(t, w, 200)
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("history is cacheable")
		}
		var result struct {
			Items      []presenceHistoryItem `json:"items"`
			NextCursor *string               `json:"nextCursor"`
			AccountID  string                `json:"accountId"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.AccountID != owner || len(result.Items) > 2 {
			t.Fatal("wrong account or page size")
		}
		for _, it := range result.Items {
			if seen[it.ID] || it.ID == "other-account" || it.ID == "future-record" {
				t.Fatal("duplicate, shifted or foreign history")
			}
			if it.ChannelID == nil || *it.ChannelID != "UCabcdefghijklmnopqrstuv" {
				t.Fatal("channel identity missing")
			}
			if it.ID == "record-06" && it.Progress != 15 {
				t.Fatal("progress milliseconds were not converted to seconds")
			}
			seen[it.ID] = true
		}
		pages++
		if result.NextCursor == nil {
			break
		}
		cursor = *result.NextCursor
		if pages == 1 {
			// A concurrent newer playback must not shift the remaining pages.
			insert(owner, "future-record", time.Now().Add(time.Hour).UnixMilli())
			presenceWant(t, presenceCall(rt, "GET", "/presence/history?cursor="+url.QueryEscape(cursor), otherToken, ""), 400)
		}
		if pages > 10 {
			t.Fatal("cursor did not terminate")
		}
	}
	if len(seen) != 7 || pages != 4 {
		t.Fatal("incomplete export", len(seen), pages)
	}
	for _, query := range []string{"limit=0", "limit=-1", "limit=1001", "limit=no", "cursor=broken", "cursor=" + strings.Repeat("a", 4097)} {
		presenceWant(t, presenceCall(rt, "GET", "/presence/history?"+query, token, ""), 400)
	}
	// Grant changes and reading history do not mutate saved records.
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM history WHERE user_id = $1", owner).Scan(&count); err != nil || count != 8 {
		t.Fatal("history changed", count, err)
	}
}

func TestPresenceKeyCreationLimitIsConcurrent(t *testing.T) {
	pool, _ := presenceTestDB(t)
	s, rt := presenceTestServer(t, pool, slog.New(slog.DiscardHandler))
	_, access := presenceTestAccount(t, s, "limit-owner")
	var wg sync.WaitGroup
	codes := make(chan int, 14)
	for i := 0; i < 14; i++ {
		wg.Go(func() { codes <- presenceCall(rt, "POST", "/presence/keys", access, `{"name":"Concurrent"}`).Code })
	}
	wg.Wait()
	close(codes)
	created, limited := 0, 0
	for code := range codes {
		switch code {
		case 201:
			created++
		case 409:
			limited++
		default:
			t.Fatal("unexpected key creation status", code)
		}
	}
	if created != 10 || limited != 4 {
		t.Fatal("key limit was not enforced", created, limited)
	}
}

func TestPresenceDatabaseFailureIsNotAnAuthenticationFailure(t *testing.T) {
	pool, _ := presenceTestDB(t)
	var logs bytes.Buffer
	s, rt := presenceTestServer(t, pool, slog.New(slog.NewTextHandler(&logs, nil)))
	_, access := presenceTestAccount(t, s, "failure-owner")
	_, token := presenceCreateKey(t, rt, access, `{"name":"Failure test"}`)
	pool.Close()
	presenceWant(t, presenceCall(rt, "GET", "/presence/identity", token, ""), 500)
	if !strings.Contains(logs.String(), "request failed") || strings.Contains(logs.String(), token) || strings.Contains(logs.String(), access) {
		t.Fatal("database failure not diagnosed safely")
	}
}
