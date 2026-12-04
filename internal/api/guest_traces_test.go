package api

import (
	"context"
	"os"
	"testing"
	"time"

	"typetype.dev/server/internal/db"
)

func TestGuestsNeverKeepWatchHistory(t *testing.T) {
	off, err := (&Server{}).watchHistoryOff(context.Background(), "guest:"+contentPlaybackNonce())
	if err != nil || !off {
		t.Fatalf("guest history off = %v, %v", off, err)
	}
}

// TestPurgeGuestTraces runs against the test database (TEST_DATABASE_URL): the history, progress and searches of
// guests are dropped, those of accounts stay.
func TestPurgeGuestTraces(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s := &Server{DB: pool}
	nonce := contentPlaybackNonce()
	guest, account := "guest:"+nonce, "guest-traces-test-"+nonce
	now := time.Now().UnixMilli()
	video := "https://www.youtube.com/watch?v=dQw4w9WgXcQ"
	for _, user := range []string{guest, account} {
		if _, err := pool.Exec(ctx, `INSERT INTO history (id, user_id, url, title, thumbnail, channel_name, channel_url, channel_avatar,
duration, progress, watched_at) VALUES ($1, $2, $3, 't', '', 'c', '', '', 1, 0, $4)`, "h-"+user, user, video, now); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, "INSERT INTO progress (user_id, video_url, position, updated_at) VALUES ($1, $2, 1, $3)",
			user, video, now); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, "INSERT INTO search_history (id, user_id, term, searched_at) VALUES ($1, $2, 'term', $3)",
			"s-"+user, user, now); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, table := range []string{"history", "progress", "search_history"} {
			pool.Exec(ctx, "DELETE FROM "+table+" WHERE user_id = $1", account)
		}
	})
	if _, err := s.purgeGuestTraces(ctx); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"history", "progress", "search_history"} {
		var guests, accounts int
		pool.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE user_id = $1", guest).Scan(&guests)
		pool.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE user_id = $1", account).Scan(&accounts)
		if guests != 0 || accounts != 1 {
			t.Fatalf("%s: %d guest rows, %d account rows", table, guests, accounts)
		}
	}
}
