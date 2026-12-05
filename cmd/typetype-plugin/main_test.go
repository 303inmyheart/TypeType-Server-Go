package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func buildFixture(t *testing.T) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "fixture.wasm")
	cmd := exec.Command(filepath.Join(runtime.GOROOT(), "bin", "go"), "build", "-buildvcs=false", "-buildmode=c-shared", "-o", out, ".")
	cmd.Dir = filepath.Join("..", "..", "internal", "plugins", "testdata", "fixture")
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v: %s", err, b)
	}
	return out
}

func TestCommands(t *testing.T) {
	wasm := buildFixture(t)
	cases := []struct {
		args    []string
		out     string
		failure string
	}{
		{args: []string{"validate", wasm}, out: `"id": "dev.typetype.fixture"`},
		{args: []string{"test", wasm}, out: "1 manifest tests passed"},
		{args: []string{"run", wasm, "search", "hello"}, out: `"url": "https://videos.example.org/w/1"`},
		{args: []string{"run", wasm, "search", "notfound"}, failure: "upstream_not_found (upstream)"},
		{args: []string{"run", wasm, "search", "javascript"}, failure: "plugin_invalid_output (plugin)"},
		{args: []string{"run", wasm, "trending"}, failure: "plugin_unsupported (plugin)"},
		{args: []string{"run", wasm, "upload"}, failure: `unknown function "upload"`},
		{args: []string{"lint", wasm}, failure: `unknown command "lint"`},
		{args: []string{"test", filepath.Join(t.TempDir(), "missing.wasm")}, failure: "no such file"},
	}
	for _, c := range cases {
		var stdout, stderr bytes.Buffer
		err := run(c.args, &stdout, &stderr)
		switch {
		case c.failure == "" && err != nil:
			t.Fatalf("%v: %v", c.args, err)
		case c.failure != "" && (err == nil || !strings.Contains(err.Error(), c.failure)):
			t.Fatalf("%v: got %v, want %q", c.args, err, c.failure)
		case !strings.Contains(stdout.String(), c.out):
			t.Fatalf("%v: output %s", c.args, stdout.String())
		}
	}
}
