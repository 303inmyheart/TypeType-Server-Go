package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"typetype.dev/server/internal/db"
)

func presencePtr[T any](v T) *T { return &v }

func TestPresencePlaybackKeepsMetadataWithoutAdminTracking(t *testing.T) {
	for _, sessions := range []bool{false, true} {
		t.Run(map[bool]string{false: "presence-only", true: "admin-sessions"}[sessions], func(t *testing.T) {
			a := newActivity()
			report := func(kind string, req activityRequest) {
				a.report("user", kind, &req, "synthetic-agent", sessions, true)
			}
			report("start", activityRequest{DeviceID: presencePtr("first"), VideoURL: presencePtr("https://www.twitch.tv/synthetic_channel"), Title: presencePtr("Synthetic live"), ChannelURL: presencePtr("https://www.twitch.tv/synthetic_channel/?secret=strip#fragment"), ChannelID: presencePtr("12345"), ChannelName: presencePtr("Synthetic channel"), Thumbnail: presencePtr("https://image.example/cover"), IsLive: presencePtr(true), PlaybackSpeed: presencePtr(1.25)})
			report("progress", activityRequest{DeviceID: presencePtr("first"), PositionMs: 32000, Paused: true})
			p := a.presence["user"]
			if p.ChannelURL == nil || *p.ChannelURL != "https://www.twitch.tv/synthetic_channel" || p.ChannelID == nil || *p.ChannelID != "12345" || p.IsLive == nil || !*p.IsLive || p.PlaybackSpeed == nil || *p.PlaybackSpeed != 1.25 || p.Thumbnail == nil || p.ChannelName == nil || p.PositionMs != 32000 || !p.Paused {
				t.Fatal("progress lost playback metadata")
			}
			report("progress", activityRequest{DeviceID: presencePtr("second"), PositionMs: 1})
			if a.presence["user"].Title != "Synthetic live" {
				t.Fatal("unknown device inherited playback")
			}
			report("stop", activityRequest{DeviceID: presencePtr("second")})
			if _, ok := a.presence["user"]; !ok {
				t.Fatal("another device cleared the active playback")
			}
			report("progress", activityRequest{DeviceID: presencePtr("first"), IsLive: presencePtr(false), PlaybackSpeed: presencePtr(1.0)})
			p = a.presence["user"]
			if p.IsLive == nil || *p.IsLive || p.PlaybackSpeed == nil || *p.PlaybackSpeed != 1.0 {
				t.Fatal("explicit false/default values ignored")
			}
			report("progress", activityRequest{DeviceID: presencePtr("first"), VideoURL: presencePtr("https://video.example/new"), Title: presencePtr("New video")})
			p = a.presence["user"]
			if p.ChannelID != nil || p.ChannelURL != nil || p.IsLive != nil || p.PlaybackSpeed != nil || p.Thumbnail != nil {
				t.Fatal("new video inherited old metadata")
			}
			report("stop", activityRequest{DeviceID: presencePtr("first")})
			if _, ok := a.presence["user"]; ok {
				t.Fatal("stop kept presence")
			}
			report("progress", activityRequest{DeviceID: presencePtr("first"), PositionMs: 99})
			if _, ok := a.presence["user"]; ok {
				t.Fatal("progress resurrected stopped playback")
			}
			if !sessions && len(a.sessions) != 0 {
				t.Fatal("admin sessions recorded while disabled")
			}
			// A stale device cannot resurrect old metadata after the presence TTL.
			a.playbacks["user|first|"] = nowPlaying{VideoURL: "https://video.example/stale", UpdatedAt: time.Now().Add(-presenceTTL - time.Second).UnixMilli()}
			report("progress", activityRequest{DeviceID: presencePtr("first"), PositionMs: 1})
			if len(a.playbacks) != 0 {
				t.Fatal("stale playback state retained")
			}
		})
	}
}

func TestPresenceChannelIDsAreNotGuessedFromNamesOrHandles(t *testing.T) {
	for _, tc := range []struct{ url, want string }{
		{"https://www.youtube.com/channel/UCabcdefghijklmnopqrstuv?query=discard", "UCabcdefghijklmnopqrstuv"},
		{"https://youtube.com/@synthetic", ""},
		{"https://www.twitch.tv/synthetic", ""},
		{"https://space.bilibili.com/12345/", "12345"},
		{"https://www.nicovideo.jp/user/6789", "6789"},
		{"https://ch.nicovideo.jp/ch1234", "ch1234"},
		{"https://youtube.com.evil.example/channel/UCabcdefghijklmnopqrstuv", ""},
		{"https://user:credential@www.youtube.com/channel/UCabcdefghijklmnopqrstuv", ""},
		{"javascript:invalid", ""},
	} {
		t.Run(tc.url, func(t *testing.T) {
			got := presenceChannelID(&tc.url)
			if (got == nil && tc.want != "") || (got != nil && *got != tc.want) {
				t.Fatalf("got %v, want %q", got, tc.want)
			}
		})
	}
}

func TestPresencePlaybackHTTPAndLegacyChannelMetadata(t *testing.T) {
	pool, _ := presenceTestDB(t)
	s, rt := presenceTestServer(t, pool, slog.New(slog.DiscardHandler))
	owner, access := presenceTestAccount(t, s, "playback-owner")
	_, token := presenceCreateKey(t, rt, access, `{"name":"Presence"}`)
	read := func() *nowPlaying {
		t.Helper()
		w := presenceCall(rt, "GET", "/presence/now-playing", token, "")
		presenceWant(t, w, 200)
		var result struct {
			Active     bool        `json:"active"`
			NowPlaying *nowPlaying `json:"nowPlaying"`
			AccountID  string      `json:"accountId"`
			InstanceID string      `json:"instanceId"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.AccountID != owner || result.InstanceID == "" || result.Active != (result.NowPlaying != nil) {
			t.Fatal("invalid presence envelope")
		}
		return result.NowPlaying
	}
	if read() != nil {
		t.Fatal("presence invented without a playback report")
	}
	body := `{"deviceId":"tv","videoUrl":"https://www.twitch.tv/synthetic_channel","title":"Synthetic live","channelName":"Synthetic channel","channelUrl":"https://www.twitch.tv/synthetic_channel","channelId":"12345","isLive":true,"playbackSpeed":1.25,"positionMs":5000}`
	presenceWant(t, presenceCall(rt, "POST", "/api/sessions/playback/start", access, body), http.StatusNoContent)
	p := read()
	if p == nil || p.IsLive == nil || !*p.IsLive || p.PlaybackSpeed == nil || *p.PlaybackSpeed != 1.25 || p.ChannelID == nil || *p.ChannelID != "12345" {
		t.Fatal("extended playback fields missing")
	}
	for _, patch := range []string{`"playbackSpeed":0`, `"playbackSpeed":-1`, `"playbackSpeed":17`, `"playbackSpeed":"fast"`, `"isLive":"yes"`, `"channelUrl":"javascript:bad"`, `"channelUrl":"https://user:secret@example.test/channel"`, `"channelId":"` + strings.Repeat("a", 201) + `"`} {
		presenceWant(t, presenceCall(rt, "POST", "/sessions/playback/progress", access, `{"deviceId":"tv",`+patch+`}`), 400)
	}
	if p = read(); p == nil || p.PositionMs != 5000 || !*p.IsLive {
		t.Fatal("invalid request changed playback")
	}
	presenceWant(t, presenceCall(rt, "POST", "/sessions/playback/progress", access, `{"deviceId":"tv","positionMs":7000,"paused":true}`), 204)
	if p = read(); p == nil || !p.Paused || p.PositionMs != 7000 || p.ChannelID == nil || !*p.IsLive {
		t.Fatal("partial progress erased metadata")
	}
	// An older client can obtain current channel identity from its own saved video.
	video := "https://www.youtube.com/watch?v=abcdefghijk"
	channel := "https://www.youtube.com/channel/UCabcdefghijklmnopqrstuv"
	if _, err := pool.Exec(context.Background(), `INSERT INTO history (id,user_id,url,title,thumbnail,channel_name,channel_url,duration,progress,watched_at) VALUES ('legacy-current',$1,$2,'Synthetic','','Duplicate channel name',$3,120,0,1)`, owner, video, channel); err != nil {
		t.Fatal(err)
	}
	presenceWant(t, presenceCall(rt, "POST", "/sessions/playback/start", access, `{"deviceId":"tv","videoUrl":"`+video+`","title":"Legacy client video","channelName":"Duplicate channel name"}`), 204)
	if p = read(); p == nil || p.ChannelURL == nil || *p.ChannelURL != channel || p.ChannelID == nil || p.IsLive != nil || p.PlaybackSpeed != nil {
		t.Fatal("legacy channel enrichment or unknown metadata incorrect")
	}
	s.activity.mu.Lock()
	p2 := s.activity.presence[owner]
	p2.UpdatedAt = time.Now().Add(-presenceTTL - time.Second).UnixMilli()
	s.activity.presence[owner] = p2
	s.activity.mu.Unlock()
	if read() != nil {
		t.Fatal("stale presence still active")
	}
	presenceWant(t, presenceCall(rt, "POST", "/sessions/playback/stop", access, `{"deviceId":"tv"}`), 204)
	if read() != nil {
		t.Fatal("stop did not clear playback")
	}
}

func TestPresenceMigrationKeepsOldKeysAndHistory(t *testing.T) {
	pool, dsn := presenceTestDB(t)
	s, rt := presenceTestServer(t, pool, slog.New(slog.DiscardHandler))
	user, access := presenceTestAccount(t, s, "migration-owner")
	_, token := presenceCreateKey(t, rt, access, `{"name":"Old key"}`)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO history (id,user_id,url,title,thumbnail,channel_name,channel_url,duration,progress,watched_at) VALUES ('kept-record',$1,'https://video.example/kept','Kept','','','',100,1,1)`, user); err != nil {
		t.Fatal(err)
	}
	// Recreate the pre-extension shape and force the normal upgrade path.
	if _, err := pool.Exec(ctx, `ALTER TABLE presence_keys DROP COLUMN history_read; DROP TABLE go_instance_identity; UPDATE go_schema_state SET digest = 'before-presence-extension'`); err != nil {
		t.Fatal(err)
	}
	upgraded, err := db.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	_, routes := presenceTestServer(t, upgraded, slog.New(slog.DiscardHandler))
	presenceWant(t, presenceCall(routes, "GET", "/presence/identity", token, ""), 200)
	presenceWant(t, presenceCall(routes, "GET", "/presence/history", token, ""), 403)
	var count int
	if err := upgraded.QueryRow(ctx, "SELECT count(*) FROM history WHERE user_id = $1", user).Scan(&count); err != nil || count != 1 {
		t.Fatal("migration lost history", err)
	}
	var hash string
	if err := upgraded.QueryRow(ctx, "SELECT token_hash FROM presence_keys WHERE user_id = $1", user).Scan(&hash); err != nil || hash != presenceHash(token) {
		t.Fatal("migration replaced key", err)
	}
}

func TestPresenceForgetRemovesPrivatePlaybackState(t *testing.T) {
	a := newActivity()
	for _, user := range []string{"deleted", "deleted-profile", "remaining"} {
		a.report(user, "start", &activityRequest{DeviceID: presencePtr("tv"), VideoURL: presencePtr("https://video.example/synthetic"), Title: presencePtr("Synthetic")}, "", false, true)
	}
	a.forget([]string{"deleted", "deleted-profile"})
	if len(a.presence) != 1 || len(a.presenceOwners) != 1 || len(a.playbacks) != 1 || a.playbacks["remaining|tv|"].VideoURL == "" {
		t.Fatal("deleted account playback state remained or another account was removed")
	}
}
