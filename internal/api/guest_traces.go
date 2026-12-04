package api

import (
	"context"
	"strings"
	"time"

	"typetype.dev/server/internal/store"
)

func isGuest(user string) bool {
	return strings.HasPrefix(user, "guest:")
}

// watchHistoryOff tells whether nothing of what a user watches or searches may be stored: guests never keep a
// history, signed-in users choose it in their settings.
func (s *Server) watchHistoryOff(ctx context.Context, user string) (bool, error) {
	if isGuest(user) {
		return true, nil
	}
	st, err := store.GetSettings(ctx, s.DB, user)
	return st.DisableWatchHistory, err
}

// purgeGuestTraces drops the history, progress and searches that guests left before guests stopped keeping them.
func (s *Server) purgeGuestTraces(ctx context.Context) (int64, error) {
	var total int64
	for _, table := range []string{"history", "progress", "search_history"} {
		tag, err := s.DB.Exec(ctx, "DELETE FROM "+table+" WHERE user_id LIKE 'guest:%'")
		if err != nil {
			return total, err
		}
		total += tag.RowsAffected()
	}
	return total, nil
}

func (s *Server) startGuestPurge() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		n, err := s.purgeGuestTraces(ctx)
		if err != nil {
			s.Log.Warn("guest_traces purge failed", "err", err)
			return
		}
		if n > 0 {
			s.Log.Info("guest_traces purged", "rows", n)
		}
	}()
}
