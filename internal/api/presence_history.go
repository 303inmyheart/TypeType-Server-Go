package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"typetype.dev/server/internal/httpx"
	"typetype.dev/server/internal/store"
)

type presenceHistoryCursor struct {
	AccountID  string `json:"accountId"`
	SnapshotAt int64  `json:"snapshotAt"`
	WatchedAt  int64  `json:"watchedAt"`
	ID         string `json:"id"`
}

type presenceHistoryItem struct {
	historyItem
	ChannelID *string `json:"channelId"`
}

// Keyset paging keeps identical timestamps and new playback from shifting page
// offsets. This exports stored records, not an assertion of completed viewing.
func (s *Server) presenceHistory(w http.ResponseWriter, r *http.Request, user string, _ bool) {
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 1000 {
			plain(w, r, http.StatusBadRequest, "limit must be between 1 and 1000")
			return
		}
		limit = n
	}
	c := presenceHistoryCursor{AccountID: user, SnapshotAt: time.Now().UnixMilli()}
	where := "h.user_id = $1 AND h.watched_at <= $2"
	args := []any{user, c.SnapshotAt}
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		var b []byte
		var err error
		if len(raw) <= 4096 {
			b, err = base64.RawURLEncoding.DecodeString(raw)
		}
		if len(b) == 0 || err != nil || json.Unmarshal(b, &c) != nil || c.AccountID != user || c.SnapshotAt < 0 || c.SnapshotAt > time.Now().UnixMilli() || c.WatchedAt > c.SnapshotAt || c.ID == "" || len(c.ID) > 200 {
			plain(w, r, http.StatusBadRequest, "Invalid history cursor")
			return
		}
		args[1] = c.SnapshotAt
		args = append(args, c.WatchedAt, c.ID)
		where += " AND (h.watched_at < $3 OR (h.watched_at = $3 AND h.id < $4))"
	}
	args = append(args, limit+1)
	rows, err := s.DB.Query(r.Context(), `SELECT h.id, h.url, h.title, h.thumbnail, h.channel_name, h.channel_url, h.channel_avatar,
h.duration, GREATEST(h.progress, COALESCE(p.position, 0) / 1000), h.watched_at
FROM history h LEFT JOIN progress p ON p.user_id = h.user_id AND p.video_url = h.url WHERE `+where+`
ORDER BY h.watched_at DESC, h.id DESC LIMIT $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer rows.Close()
	items := []presenceHistoryItem{}
	for rows.Next() {
		var item presenceHistoryItem
		if err := rows.Scan(&item.ID, &item.URL, &item.Title, &item.Thumbnail, &item.ChannelName, &item.ChannelURL, &item.ChannelAvatar, &item.Duration, &item.Progress, &item.WatchedAt); err != nil {
			s.fail(w, r, err)
			return
		}
		item.Title, item.Thumbnail = store.FallbackTitle(item.Title, item.URL), store.FallbackThumbnail(item.Thumbnail, item.URL)
		if u := presenceChannelURL(&item.ChannelURL); u != nil {
			item.ChannelURL = *u
		}
		item.ChannelID = presenceChannelID(&item.ChannelURL)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		s.fail(w, r, err)
		return
	}
	rows.Close()
	var next *string
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		c.WatchedAt, c.ID = last.WatchedAt, last.ID
		b, err := json.Marshal(c)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		value := base64.RawURLEncoding.EncodeToString(b)
		next = &value
	}
	id, err := s.presenceInstanceID(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items, "nextCursor": next, "snapshotAt": c.SnapshotAt, "instanceId": id, "accountId": user})
}
