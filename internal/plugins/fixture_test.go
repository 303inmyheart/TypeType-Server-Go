package plugins

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

var (
	fixtureOnce sync.Map
	fixtureDir  string
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "plugin-fixtures")
	if err != nil {
		panic(err)
	}
	fixtureDir = dir
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// fixture builds testdata/fixture for one manifest flavour, once per test binary.
func fixture(t testing.TB, flavour string) []byte {
	t.Helper()
	v, _ := fixtureOnce.LoadOrStore(flavour, sync.OnceValues(func() ([]byte, error) {
		out := filepath.Join(fixtureDir, flavour+".wasm")
		cmd := exec.Command(filepath.Join(runtime.GOROOT(), "bin", "go"), "build", "-buildmode=c-shared",
			"-ldflags", "-X main.flavour="+flavour, "-o", out, ".")
		cmd.Dir = filepath.Join("testdata", "fixture")
		cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
		if b, err := cmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("%v: %s", err, b)
		}
		return os.ReadFile(out)
	}))
	b, err := v.(func() ([]byte, error))()
	if err != nil {
		t.Fatalf("build fixture %s: %v", flavour, err)
	}
	return b
}

type memKV struct {
	mu sync.Mutex
	m  map[string]string
}

func (k *memKV) Get(_ context.Context, key string) (string, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	v, ok := k.m[key]
	return v, ok, nil
}

func (k *memKV) Set(_ context.Context, key, value string, _ time.Duration) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.m == nil {
		k.m = map[string]string{}
	}
	k.m[key] = value
	return nil
}

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func testRuntime(limits Limits) *Runtime {
	return NewRuntime(limits, &memKV{}, quiet, "", filepath.Join(fixtureDir, "cache"))
}

func loadFixture(t *testing.T, rt *Runtime, flavour string, settings map[string]any) *module {
	t.Helper()
	m, err := rt.Load(context.Background(), fixture(t, flavour), settings)
	if err != nil {
		t.Fatalf("load %s: %v", flavour, err)
	}
	t.Cleanup(func() { m.close(context.Background()) })
	return m
}
