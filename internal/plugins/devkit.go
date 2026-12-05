package plugins

import (
	"context"
	"sync"
	"time"
)

// MemoryKV is a KV held in memory, for tools that run a plugin outside the server.
type MemoryKV struct {
	mu sync.Mutex
	m  map[string]string
}

func (k *MemoryKV) Get(_ context.Context, key string) (string, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	v, ok := k.m[key]
	return v, ok, nil
}

func (k *MemoryKV) Set(_ context.Context, key, value string, _ time.Duration) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.m == nil {
		k.m = map[string]string{}
	}
	k.m[key] = value
	return nil
}

// Open loads wasm with the server's engine and limits, without installing it, so an author can call it directly.
func Open(ctx context.Context, rt *Runtime, wasm []byte, settings map[string]any) (*Plugin, error) {
	mod, err := rt.Load(ctx, wasm, settings)
	if err != nil {
		return nil, err
	}
	return newPlugin(FirstServiceID, mod, rt.env.kv, rt.env.log), nil
}

// Test runs the manifest tests the server runs before it puts a version in service.
func (p *Plugin) Test(ctx context.Context) error { return runTests(ctx, p.module()) }

// Close frees the plugin's instances.
func (p *Plugin) Close() { p.module().retire() }
