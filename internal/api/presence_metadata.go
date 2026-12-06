package api

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"typetype.dev/server/internal/db"
)

var presenceYouTubeChannel = regexp.MustCompile(`^UC[A-Za-z0-9_-]{22}$`)
var presenceNumericID = regexp.MustCompile(`^[0-9]+$`)

func presenceChannelURL(raw *string) *string {
	if raw == nil {
		return nil
	}
	u, err := url.Parse(strings.TrimSpace(*raw))
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return nil
	}
	v := db.CanonicalChannelURL(u.String())
	return &v
}

// Only extract provider IDs that the URL actually identifies. In particular a
// YouTube handle or Twitch login is not an immutable channel/broadcaster ID.
func presenceChannelID(raw *string) *string {
	canonical := presenceChannelURL(raw)
	if canonical == nil {
		return nil
	}
	u, _ := url.Parse(*canonical)
	path := strings.Trim(u.Path, "/")
	var id string
	switch strings.ToLower(u.Hostname()) {
	case "youtube.com", "www.youtube.com", "m.youtube.com":
		if value, ok := strings.CutPrefix(path, "channel/"); ok && presenceYouTubeChannel.MatchString(value) {
			id = value
		}
	case "space.bilibili.com":
		if presenceNumericID.MatchString(path) {
			id = path
		}
	case "www.nicovideo.jp", "nicovideo.jp":
		if value, ok := strings.CutPrefix(path, "user/"); ok && presenceNumericID.MatchString(value) {
			id = value
		}
	case "ch.nicovideo.jp":
		if strings.HasPrefix(path, "ch") && presenceNumericID.MatchString(strings.TrimPrefix(path, "ch")) {
			id = path
		}
	}
	if id == "" {
		return nil
	}
	return &id
}

// Legacy clients already save channel URLs in history. Read only the metadata
// of the reported current video; never resolve channels by a non-unique name.
func (s *Server) fillPresenceChannel(r *http.Request, user string, np *nowPlaying) error {
	if np.ChannelURL == nil {
		var raw string
		err := s.DB.QueryRow(r.Context(), `SELECT channel_url FROM history WHERE user_id = $1 AND url = $2 AND channel_url <> '' ORDER BY watched_at DESC, id DESC LIMIT 1`, user, np.VideoURL).Scan(&raw)
		if err != nil && !isNoRows(err) {
			return err
		}
		if err == nil {
			np.ChannelURL = presenceChannelURL(&raw)
		}
	}
	if np.ChannelID == nil {
		np.ChannelID = presenceChannelID(np.ChannelURL)
	}
	return nil
}
