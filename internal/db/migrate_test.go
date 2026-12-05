package db

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// TestMigrateSkipsWhatAPeerAppliedWhileWaiting runs against the test database server (TEST_DATABASE_URL) in a database
// of its own: a server that waited on the schema lock must not replay the schema its peer applied meanwhile.
func TestMigrateSkipsWhatAPeerAppliedWhileWaiting(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	fresh := freshDatabase(ctx, t, dsn)
	peer, err := pgx.Connect(ctx, fresh)
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close(ctx)
	tx, err := peer.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(7210593)"); err != nil {
		t.Fatal(err)
	}
	opened := make(chan error, 1)
	go func() {
		pool, err := Open(ctx, fresh)
		if err == nil {
			pool.Close()
		}
		opened <- err
	}()
	waitForLockWaiter(ctx, t, peer)
	if _, err := tx.Exec(ctx, "CREATE TABLE go_schema_state (id INT PRIMARY KEY, digest TEXT NOT NULL, applied_at BIGINT NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "INSERT INTO go_schema_state (id, digest, applied_at) VALUES (1, $1, 42)", schemaDigest); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-opened; err != nil {
		t.Fatal(err)
	}
	var appliedAt int64
	if err := peer.QueryRow(ctx, "SELECT applied_at FROM go_schema_state WHERE id = 1").Scan(&appliedAt); err != nil {
		t.Fatal(err)
	}
	if appliedAt != 42 {
		t.Fatalf("the waiting server replayed the schema (applied_at %d)", appliedAt)
	}
}

func freshDatabase(ctx context.Context, t *testing.T, dsn string) string {
	t.Helper()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("migrate_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		admin.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)")
		admin.Close(context.Background())
	})
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	return u.String()
}

func waitForLockWaiter(ctx context.Context, t *testing.T, conn *pgx.Conn) {
	t.Helper()
	for {
		var waiting bool
		err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
AND database = (SELECT oid FROM pg_database WHERE datname = current_database()))`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal("the server never waited on the schema lock")
		case <-time.After(20 * time.Millisecond):
		}
	}
}
