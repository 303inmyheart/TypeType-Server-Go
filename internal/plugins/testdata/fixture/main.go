// Command fixture is the plugin the runtime tests load. Each behaviour, good or hostile, is picked by the request:
// a search query, a video URL path, or the manifest flavour set at build time.
package main

import (
	"encoding/json"
	"strings"

	"github.com/extism/go-pdk"
)

var flavour = "good"

//go:wasmimport extism:host/user tt_http_fetch
func ttHTTPFetch(uint64) uint64

//go:wasmimport extism:host/user tt_http_fetch_all
func ttHTTPFetchAll(uint64) uint64

//go:wasmimport extism:host/user tt_kv_get
func ttKVGet(uint64) uint64

//go:wasmimport extism:host/user tt_kv_set
func ttKVSet(uint64) uint64

func host(fn func(uint64) uint64, v any) []byte {
	b, _ := json.Marshal(v)
	mem := pdk.AllocateBytes(b)
	out := pdk.FindMemory(fn(mem.Offset()))
	return out.ReadBytes()
}

func ok(v any) int32 {
	pdk.OutputJSON(map[string]any{"ok": v})
	return 0
}

func fail(code, detail string) int32 {
	pdk.OutputJSON(map[string]any{"error": map[string]string{"code": code, "detail": detail}})
	return 0
}

func manifest() map[string]any {
	m := map[string]any{
		"id": "dev.typetype.fixture", "version": "1.0.0", "api": 1, "name": "Fixture", "license": "GPL-3.0-only",
		"capabilities": []string{"search", "video", "comments"},
		"network":      map[string]any{"fetch": []string{"setting:hosts"}, "media": []string{"media.example.org"}, "urls": []string{"videos.example.org"}},
		"settings":     []map[string]any{{"key": "hosts", "label": "Hosts", "type": "list", "default": []string{"api.example.org"}}},
		"tests":        []map[string]any{{"function": "search", "input": map[string]string{"query": "hello"}, "nonEmpty": true}},
	}
	switch flavour {
	case "bad-manifest":
		m["id"] = "Not An Id"
	case "v2":
		m["version"] = "2.0.0"
	case "v2-more-hosts":
		m["version"] = "2.0.0"
		m["network"].(map[string]any)["media"] = []string{"*"}
	case "v2-failing-test":
		m["version"] = "2.0.0"
		m["tests"] = []map[string]any{{"function": "search", "input": map[string]string{"query": "empty"}, "nonEmpty": true}}
	}
	return m
}

//go:wasmexport info
func info() int32 { return ok(manifest()) }

func item(n string) map[string]any {
	return map[string]any{"url": "https://videos.example.org/w/" + n, "title": "Video <b>" + n + "</b>",
		"thumbnailUrl": "https://media.example.org/" + n + ".jpg"}
}

//go:wasmexport search
func search() int32 {
	var req struct{ Query string }
	pdk.InputJSON(&req)
	switch req.Query {
	case "loop":
		for {
		}
	case "oom":
		var keep [][]byte
		for {
			keep = append(keep, make([]byte, 1<<20))
		}
	case "trap":
		panic("fixture trap")
	case "empty":
		return ok(map[string]any{"items": []any{}})
	case "javascript":
		return ok(map[string]any{"items": []any{map[string]any{"url": "javascript:alert(1)", "title": "x"}}})
	case "http":
		it := item("1")
		it["thumbnailUrl"] = "http://media.example.org/1.jpg"
		return ok(map[string]any{"items": []any{item("0"), it}})
	case "garbage":
		pdk.OutputString("not json")
		return 0
	case "huge":
		pdk.OutputString(`{"ok":{"items":[],"pad":"` + strings.Repeat("x", 3<<20) + `"}}`)
		return 0
	case "notfound":
		return fail("not_found", "no such thing")
	case "badcode":
		return fail("server_error", "made up")
	case "config":
		v, _ := pdk.GetConfig("hosts")
		return ok(map[string]any{"items": []any{item(strings.Trim(v, `[]"`))}})
	case "kv":
		host(ttKVSet, map[string]any{"key": "k", "value": "stored"})
		var v string
		json.Unmarshal(host(ttKVGet, "k"), &v)
		return ok(map[string]any{"items": []any{item(v)}})
	}
	if urls, found := strings.CutPrefix(req.Query, "fetchall "); found {
		var reqs []map[string]any
		for _, u := range strings.Fields(urls) {
			reqs = append(reqs, map[string]any{"url": u, "timeoutMs": 1000})
		}
		var res []struct {
			Body  string
			Error *struct{ Code string }
		}
		json.Unmarshal(host(ttHTTPFetchAll, reqs), &res)
		var items []any
		for _, r := range res {
			if r.Error != nil {
				items = append(items, item("error-"+r.Error.Code))
			} else {
				items = append(items, item(strings.TrimSpace(r.Body)))
			}
		}
		return ok(map[string]any{"items": items})
	}
	if url, found := strings.CutPrefix(req.Query, "fetch "); found {
		var res struct {
			Status int
			Body   string
			Error  *struct{ Code, Detail string }
		}
		json.Unmarshal(host(ttHTTPFetch, map[string]string{"url": url}), &res)
		if res.Error != nil {
			return ok(map[string]any{"items": []any{item("error-" + res.Error.Code)}})
		}
		return ok(map[string]any{"items": []any{item(strings.TrimSpace(res.Body))}})
	}
	return ok(map[string]any{"items": []any{item("1"), item("2")}, "nextPage": "p2"})
}

//go:wasmexport video
func video() int32 {
	var req struct{ URL string }
	pdk.InputJSON(&req)
	v := item("1")
	v["description"] = "<p>Hello<br>world</p><script>alert(1)</script>"
	v["streams"] = map[string]any{"hls": "https://media.example.org/master.m3u8",
		"files": []any{map[string]any{"url": "https://media.example.org/720.mp4", "mimeType": "video/mp4", "kind": "muxed", "height": 720}}}
	if strings.HasSuffix(req.URL, "/nostreams") {
		v["streams"] = map[string]any{}
	}
	if strings.HasSuffix(req.URL, "/evilmedia") {
		v["streams"] = map[string]any{"hls": "https://evil.example.net/master.m3u8"}
	}
	return ok(v)
}

func main() {}
