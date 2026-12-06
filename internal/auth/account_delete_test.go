package auth

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"typetype.dev/server/internal/db"
)

func testPool(t *testing.T) *pgxpool.Pool {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	pool, err := db.Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestEveryUserTableIsPurged(t *testing.T) {
	pool := testPool(t)
	rows, err := pool.Query(context.Background(),
		"SELECT table_name FROM information_schema.columns WHERE table_schema = current_schema() AND column_name = 'user_id'")
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	purgedFirst := []string{"rss_feeds", "subscription_group_memberships", "playlist_videos", "playlists"}
	for _, table := range tables {
		if !slices.Contains(userTables, table) && !slices.Contains(purgedFirst, table) {
			t.Errorf("%s has a user_id column but is not cleared with its user", table)
		}
	}
}

func TestDeleteAccountRemovesEveryProfile(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	nonce := UUID()
	owner, kid, other := "del-owner-"+nonce, "del-kid-"+nonce, "del-other-"+nonce
	users := []struct{ id, role string }{{owner, "user"}, {kid, "user"}, {other, "user"}}
	t.Cleanup(func() {
		for _, u := range users {
			for _, table := range []string{"search_history", "presence_keys", "sessions"} {
				pool.Exec(ctx, "DELETE FROM "+table+" WHERE user_id = $1", u.id)
			}
			pool.Exec(ctx, "DELETE FROM users WHERE id = $1", u.id)
			pool.Exec(ctx, "DELETE FROM profile_accounts WHERE owner_user_id = $1", u.id)
		}
	})
	// The profiles go in first: db.Open in another test package gives every user without one a default profile.
	for _, id := range []string{owner, kid} {
		exec("INSERT INTO profile_accounts (profile_id, owner_user_id, display_name, is_default, last_used_at, created_at, updated_at) VALUES ($1, $2, $1, $1 = $2, 0, 0, 0) "+
			"ON CONFLICT (profile_id) DO UPDATE SET owner_user_id = EXCLUDED.owner_user_id", id, owner)
	}
	for _, u := range users {
		exec("INSERT INTO users (id, email, password_hash, name, role, created_at, updated_at) VALUES ($1, $1 || '@test', '', $1, $2, 0, 0)", u.id, u.role)
		exec("INSERT INTO search_history (id, user_id, term, searched_at) VALUES ($1 || '-s', $1, 'term', 0)", u.id)
		exec("INSERT INTO presence_keys (id, user_id, name, token_prefix, token_hash, created_at) VALUES ($1 || '-p', $1, 'k', 'p', $1 || '-h', 0)", u.id)
		exec("INSERT INTO sessions (id, user_id, token, expires_at) VALUES ($1 || '-session', $1, $1 || '-t', 0)", u.id)
	}
	p := &Profiles{db: pool}
	gone, err := p.DeleteAccount(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(gone.UserIDs)
	slices.Sort(gone.SessionIDs)
	if !slices.Equal(gone.UserIDs, []string{kid, owner}) ||
		!slices.Equal(gone.SessionIDs, []string{kid + "-session", owner + "-session"}) {
		t.Fatalf("deleted %+v", gone)
	}
	for _, q := range []string{"users WHERE id", "search_history WHERE user_id", "presence_keys WHERE user_id", "sessions WHERE user_id",
		"profile_accounts WHERE owner_user_id"} {
		var n int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM "+q+" = ANY($1)", []string{owner, kid}).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: %d rows left, %v", q, n, err)
		}
	}
	var kept int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM search_history WHERE user_id = $1", other).Scan(&kept); err != nil || kept != 1 {
		t.Errorf("another account lost its rows: %d, %v", kept, err)
	}
	if _, err := p.DeleteAccount(ctx, owner); err != ErrAccountNotFound {
		t.Errorf("second deletion: %v", err)
	}
}

func TestDeleteAccountKeepsTheLastAdmin(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	lockAdminTests(t, pool)
	var others int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM users WHERE role = 'admin'").Scan(&others); err != nil {
		t.Fatal(err)
	}
	if others > 0 {
		t.Skip("the test database already has an administrator")
	}
	t.Cleanup(func() { pool.Exec(ctx, "DELETE FROM users WHERE id = 'del-only-admin'") })
	if _, err := pool.Exec(ctx, "INSERT INTO users (id, email, password_hash, name, role, created_at, updated_at) VALUES ('del-only-admin', 'a@test', '', 'a', 'admin', 0, 0)"); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Profiles{db: pool}).DeleteAccount(ctx, "del-only-admin"); err != ErrLastAdmin {
		t.Fatalf("got %v, want ErrLastAdmin", err)
	}
}

// lockAdminTests serializes the tests that count administrators across test packages: go test runs packages in
// parallel against one database. The same lock id is taken in internal/api.
func lockAdminTests(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock(7310421)"); err != nil {
		conn.Release()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		conn.Exec(context.Background(), "SELECT pg_advisory_unlock(7310421)")
		conn.Release()
	})
}
