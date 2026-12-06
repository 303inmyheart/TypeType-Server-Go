package api

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	sessionInactivity = 5 * time.Minute
	presenceTTL       = 2 * time.Minute
)

type nowPlaying struct {
	ChannelID     *string  `json:"channelId"`
	ChannelURL    *string  `json:"channelUrl"`
	IsLive        *bool    `json:"isLive"`
	PlaybackSpeed *float64 `json:"playbackSpeed"`
	VideoURL      string   `json:"videoUrl"`
	Title         string   `json:"title"`
	Thumbnail     *string  `json:"thumbnail"`
	ChannelName   *string  `json:"channelName"`
	PositionMs    int64    `json:"positionMs"`
	DurationMs    *int64   `json:"durationMs"`
	Paused        bool     `json:"paused"`
	UpdatedAt     int64    `json:"updatedAt"`
}

type activeSession struct {
	ID             string      `json:"id"`
	UserID         string      `json:"userId"`
	ClientName     *string     `json:"clientName"`
	ClientVersion  *string     `json:"clientVersion"`
	DeviceID       *string     `json:"deviceId"`
	DeviceName     *string     `json:"deviceName"`
	DeviceType     *string     `json:"deviceType"`
	UserAgent      *string     `json:"userAgent"`
	LastActivityAt int64       `json:"lastActivityAt"`
	LastPlaybackAt *int64      `json:"lastPlaybackAt"`
	NowPlaying     *nowPlaying `json:"nowPlaying"`
}

// activity keeps who is connected and what plays, in memory only, as ActiveSessionService and PresenceService do:
// the admin view of active sessions and the presence of a user are lost on restart by design.
type activity struct {
	mu             sync.Mutex
	sessions       map[string]*activeSession
	presence       map[string]nowPlaying
	playbacks      map[string]nowPlaying
	presenceOwners map[string]string
}

func newActivity() *activity {
	return &activity{sessions: map[string]*activeSession{}, presence: map[string]nowPlaying{}, playbacks: map[string]nowPlaying{}, presenceOwners: map[string]string{}}
}

type activityRequest struct {
	ChannelID     *string  `json:"channelId"`
	ChannelURL    *string  `json:"channelUrl"`
	IsLive        *bool    `json:"isLive"`
	PlaybackSpeed *float64 `json:"playbackSpeed"`
	ClientName    *string  `json:"clientName"`
	ClientVersion *string  `json:"clientVersion"`
	DeviceID      *string  `json:"deviceId"`
	DeviceName    *string  `json:"deviceName"`
	DeviceType    *string  `json:"deviceType"`
	VideoURL      *string  `json:"videoUrl"`
	Title         *string  `json:"title"`
	Thumbnail     *string  `json:"thumbnail"`
	ChannelName   *string  `json:"channelName"`
	PositionMs    int64    `json:"positionMs"`
	DurationMs    *int64   `json:"durationMs"`
	Paused        bool     `json:"paused"`
}

func text(p *string, limit int) *string {
	if p == nil {
		return nil
	}
	t := strings.TrimSpace(*p)
	if t == "" {
		return nil
	}
	if len(t) > limit {
		t = t[:limit]
	}
	return &t
}

func (s *Server) sessionRoutes(rt *Router) {
	handle := func(kind string) http.HandlerFunc {
		return s.authed(func(w http.ResponseWriter, r *http.Request, user string) {
			var req activityRequest
			body, err := io.ReadAll(io.LimitReader(r.Body, 1<<16))
			if err != nil || json.Unmarshal(body, &req) != nil {
				plain(w, r, http.StatusBadRequest, "Invalid request body")
				return
			}
			if kind == "start" && (req.VideoURL == nil || req.Title == nil) {
				plain(w, r, http.StatusBadRequest, "Invalid request body")
				return
			}
			if kind == "start" && (strings.TrimSpace(*req.VideoURL) == "" || strings.TrimSpace(*req.Title) == "") {
				plain(w, r, http.StatusBadRequest, "Missing now playing fields")
				return
			}
			if req.PlaybackSpeed != nil && (math.IsNaN(*req.PlaybackSpeed) || math.IsInf(*req.PlaybackSpeed, 0) || *req.PlaybackSpeed <= 0 || *req.PlaybackSpeed > 16) {
				plain(w, r, http.StatusBadRequest, "playbackSpeed must be greater than 0 and at most 16")
				return
			}
			if req.ChannelURL != nil && strings.TrimSpace(*req.ChannelURL) != "" && (len(*req.ChannelURL) > 2000 || presenceChannelURL(req.ChannelURL) == nil) {
				plain(w, r, http.StatusBadRequest, "Invalid channelUrl")
				return
			}
			if req.ChannelID != nil && len(*req.ChannelID) > 200 {
				plain(w, r, http.StatusBadRequest, "channelId is too long")
				return
			}
			st, err := s.Admin.Get(r.Context())
			var keyed bool
			if kind != "activity" {
				if err := s.DB.QueryRow(r.Context(), "SELECT EXISTS (SELECT 1 FROM presence_keys WHERE user_id = $1)", user).Scan(&keyed); err != nil {
					s.fail(w, r, err)
					return
				}
			}
			s.activity.report(user, kind, &req, r.UserAgent(), err == nil && st.ActiveSessionsEnabled, keyed)
			w.WriteHeader(http.StatusNoContent)
		})
	}
	rt.Handle("POST", "/sessions/activity", handle("activity"))
	rt.Handle("POST", "/sessions/playback/start", handle("start"))
	rt.Handle("POST", "/sessions/playback/progress", handle("progress"))
	rt.Handle("POST", "/sessions/playback/stop", handle("stop"))
}

// report records the session when the admin turned session tracking on, and the presence only for a user who
// holds a presence key, as ActiveSessionService and PresenceService do separately.
func (a *activity) report(user, kind string, req *activityRequest, ua string, sessions, presence bool) {
	now := time.Now().UnixMilli()
	device := ""
	if req.DeviceID != nil {
		device = *req.DeviceID
	}
	client := ""
	if req.ClientName != nil {
		client = *req.ClientName
	}
	id := user + "|" + device + "|" + client
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, v := range a.sessions {
		if now-v.LastActivityAt > sessionInactivity.Milliseconds() {
			delete(a.sessions, k)
		}
	}
	for key, p := range a.playbacks {
		if now-p.UpdatedAt > presenceTTL.Milliseconds() {
			delete(a.playbacks, key)
		}
	}
	for key, p := range a.presence {
		if now-p.UpdatedAt > presenceTTL.Milliseconds() {
			delete(a.presence, key)
			delete(a.presenceOwners, key)
		}
	}
	rec := &activeSession{ID: id, UserID: user, ClientName: text(req.ClientName, 80), ClientVersion: text(req.ClientVersion, 80),
		DeviceID: text(req.DeviceID, 120), DeviceName: text(req.DeviceName, 120), DeviceType: text(req.DeviceType, 40),
		UserAgent: text(&ua, 300), LastActivityAt: now}
	switch kind {
	case "start", "progress":
		np := nowPlaying{}
		if p, ok := a.playbacks[id]; kind == "progress" && ok && (req.VideoURL == nil || *req.VideoURL == p.VideoURL) {
			np = p
		}
		np.PositionMs, np.Paused, np.UpdatedAt = max(0, req.PositionMs), req.Paused, now
		if req.DurationMs != nil {
			duration := max(0, *req.DurationMs)
			np.DurationMs = &duration
		}
		if req.Thumbnail != nil {
			np.Thumbnail = text(req.Thumbnail, 4000)
		}
		if req.ChannelName != nil {
			np.ChannelName = text(req.ChannelName, 200)
		}
		if req.ChannelURL != nil {
			np.ChannelURL = presenceChannelURL(req.ChannelURL)
			// Do not keep an ID belonging to the previous channel URL.
			np.ChannelID = presenceChannelID(np.ChannelURL)
		}
		if req.ChannelID != nil {
			np.ChannelID = text(req.ChannelID, 200)
		}
		if req.IsLive != nil {
			np.IsLive = req.IsLive
		}
		if req.PlaybackSpeed != nil {
			np.PlaybackSpeed = req.PlaybackSpeed
		}
		if req.VideoURL != nil {
			np.VideoURL = strings.TrimSpace(*req.VideoURL)
		}
		if req.Title != nil {
			np.Title = strings.TrimSpace(*req.Title)
		}
		if np.VideoURL != "" {
			rec.NowPlaying = &np
			if presence || sessions {
				a.playbacks[id] = np
			}
			if presence {
				a.presence[user] = np
				a.presenceOwners[user] = id
			}
		}
		if !presence {
			delete(a.presence, user)
			delete(a.presenceOwners, user)
		}

		rec.LastPlaybackAt = &now
	case "stop":
		rec.LastPlaybackAt = &now
		delete(a.playbacks, id)
		if a.presenceOwners[user] == id {
			delete(a.presence, user)
			delete(a.presenceOwners, user)
		}
	}
	if sessions {
		a.sessions[id] = rec
	}
}
