package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"typetype.dev/server/internal/sabr"
)

// openDownload starts the part's session and waits for YouTube's first answer before a byte is sent. When YouTube
// puts the token session on hold or asks for an attestation, the token session is replaced, as a playback's would
// be, and the part starts again on a new one.
func (s *Server) openDownload(w http.ResponseWriter, r *http.Request, videoID string, part, parts int, audioOnly bool) (*sabr.Session, []*sabr.Format, int64, bool) {
	for attempt := 0; ; attempt++ {
		info, audio, video, owner, ok := s.sabrSelect(w, r, videoID)
		if !ok {
			return nil, nil, 0, false
		}
		dur := audio.DurationMs.Int()
		if !audioOnly {
			dur = max(dur, video.DurationMs.Int())
		}
		dur = max(dur, 0)
		ss := s.Sabr.Create(info, videoID, owner, video, audio, dur*int64(part)/int64(parts), audioOnly, 0)
		formats := []*sabr.Format{audio}
		if !audioOnly {
			formats = append(formats, video)
		}
		if attempt > 0 || !refusedByYouTube(r.Context(), ss, audio) {
			return ss, formats, dur, true
		}
		s.Log.Warn("sabr_download_renewing", "videoId", videoID, "protection", ss.Protection())
		s.Sabr.Release(ss)
		s.renewForDownload(r.Context(), videoID)
	}
}

func refusedByYouTube(ctx context.Context, ss *sabr.Session, audio *sabr.Format) bool {
	if _, ok := ss.Init(ctx, audio.Itag, 20*time.Second); ok {
		return ss.Protection() >= 2
	}
	_, msg := ss.Failure()
	return strings.Contains(msg, "attestation")
}

type renewal struct{ done chan struct{} }

// renewForDownload replaces the token session of a video once for all the parts that met the refusal together.
func (s *Server) renewForDownload(ctx context.Context, videoID string) {
	mine := &renewal{done: make(chan struct{})}
	if other, loaded := s.downloadRenewals.LoadOrStore(videoID, mine); loaded {
		select {
		case <-other.(*renewal).done:
		case <-ctx.Done():
		}
		return
	}
	defer func() {
		s.downloadRenewals.Delete(videoID)
		close(mine.done)
	}()
	s.Sabr.Token().Renew(context.WithoutCancel(ctx), videoID)
}
