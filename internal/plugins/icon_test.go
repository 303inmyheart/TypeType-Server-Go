package plugins

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"typetype.dev/server/internal/db"
)

func pngHeader(w, h uint32) []byte {
	b := append([]byte{}, pngSignature...)
	b = append(b, 0, 0, 0, 13, 'I', 'H', 'D', 'R')
	b = binary.BigEndian.AppendUint32(b, w)
	b = binary.BigEndian.AppendUint32(b, h)
	return append(b, 8, 6, 0, 0, 0)
}

func hashOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestIconMustBeASmallSquarePNG(t *testing.T) {
	if err := checkIcon(pngHeader(256, 256)); err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{
		"svg":        []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"not square": pngHeader(256, 128),
		"too small":  pngHeader(32, 32),
		"too wide":   pngHeader(1024, 1024),
		"too heavy":  append(pngHeader(256, 256), bytes.Repeat([]byte{0}, maxIconBytes)...),
	} {
		if checkIcon(b) == nil {
			t.Errorf("%s icon was accepted", name)
		}
	}
}

func TestIconIsRefusedWhenItChangedSinceTheIndexPinnedIt(t *testing.T) {
	good, swapped := pngHeader(128, 128), pngHeader(256, 256)
	calls := 0
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if strings.HasSuffix(r.URL.Path, "swapped.png") {
			w.Write(swapped)
			return
		}
		w.Write(good)
	}))
	defer ts.Close()
	c := newCatalog()
	c.client = ts.Client()
	if _, err := c.icon(context.Background(), &Icon{URL: ts.URL + "/swapped.png", SHA256: hashOf(good)}); err == nil {
		t.Fatal("an icon that does not match its pinned sha256 was accepted")
	}
	pinned := &Icon{URL: ts.URL + "/icon.png", SHA256: hashOf(good)}
	for range 2 {
		if b, err := c.icon(context.Background(), pinned); err != nil || !bytes.Equal(b, good) {
			t.Fatalf("icon = %d bytes, %v", len(b), err)
		}
	}
	if calls != 2 {
		t.Fatalf("a pinned icon must be downloaded once, got %d requests", calls)
	}
	if _, err := c.icon(context.Background(), &Icon{URL: "http://example.org/icon.png", SHA256: hashOf(good)}); err == nil {
		t.Fatal("an icon over plain http was accepted")
	}
}

// TestInstalledIconIsServedByTheServer runs against the test database (TEST_DATABASE_URL).
func TestInstalledIconIsServedByTheServer(t *testing.T) {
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
	const id = "dev.typetype.fixture"
	clean := func() {
		pool.Exec(ctx, "DELETE FROM plugin_system")
		pool.Exec(ctx, "DELETE FROM plugins WHERE id = $1", id)
	}
	clean()
	t.Cleanup(clean)
	icon := pngHeader(128, 128)
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(icon) }))
	defer ts.Close()
	m := NewManager(pool, &MemoryKV{}, quiet, Options{CacheDir: filepath.Join(fixtureDir, "cache")})
	m.cat.client = ts.Client()
	m.Start(ctx, "", "")
	<-m.Ready()
	if err := m.SetOn(ctx, true); err != nil {
		t.Fatal(err)
	}
	wasm := fixture(t, "good")
	var approval *ApprovalError
	if _, err := m.InstallLocal(ctx, wasm, nil); !asApproval(err, &approval) {
		t.Fatalf("upload: %v", err)
	}
	if _, err := m.InstallLocal(ctx, wasm, &approval.Policy); err != nil {
		t.Fatal(err)
	}
	sid := m.ByID(id).ServiceID
	if m.IconVersion(sid) != "" {
		t.Fatal("a plugin without an icon has one")
	}
	m.storeIcon(ctx, id, &Entry{Icon: &Icon{URL: ts.URL + "/icon.png", SHA256: hashOf(icon)}})
	if v := m.IconVersion(sid); v != hashOf(icon)[:16] {
		t.Fatalf("icon version = %q", v)
	}
	if b, err := m.Icon(ctx, sid); err != nil || !bytes.Equal(b, icon) {
		t.Fatalf("stored icon = %d bytes, %v", len(b), err)
	}
	if err := m.Uninstall(ctx, id); err != nil || m.IconVersion(sid) != "" {
		t.Fatalf("the icon outlived its plugin: %v", err)
	}
}

func asApproval(err error, target **ApprovalError) bool {
	a, ok := err.(*ApprovalError)
	*target = a
	return ok
}
