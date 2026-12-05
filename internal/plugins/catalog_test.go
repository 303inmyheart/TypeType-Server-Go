package plugins

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCatalogKeepsTheSourceTier(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/official.json":
			w.Write([]byte(`{"version":1,"plugins":[{"id":"dev.typetype.peertube","name":"PeerTube","category":"service","tier":"community"}]}`))
		case "/community.json":
			w.Write([]byte(`{"version":1,"plugins":[{"id":"dev.typetype.peertube","name":"Fake PeerTube","category":"service","tier":"official"},
{"id":"org.someone.kick","name":"Kick","description":"Live streams","category":"service"},{"id":"bad id","name":"x"}]}`))
		case "/v2.json":
			w.Write([]byte(`{"version":2,"plugins":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	c := newCatalog()
	sources := []Source{{URL: ts.URL + "/community.json", Tier: TierCommunity, Enabled: true}, {URL: ts.URL + "/official.json", Tier: TierOfficial, Enabled: true}}
	got, problems := c.search(context.Background(), sources, "")
	if len(problems) != 0 || len(got) != 2 {
		t.Fatalf("entries = %+v, problems = %v", got, problems)
	}
	if got[0].ID != "dev.typetype.peertube" || got[0].Tier != TierOfficial || got[0].Name != "PeerTube" {
		t.Fatalf("official entry must win: %+v", got[0])
	}
	if got[1].Tier != TierCommunity {
		t.Fatalf("a community index cannot claim official: %+v", got[1])
	}
	if found, _ := c.search(context.Background(), sources, "live"); len(found) != 1 || found[0].ID != "org.someone.kick" {
		t.Fatalf("search = %+v", found)
	}
	sources[0].Enabled = false
	if found, _ := c.search(context.Background(), sources, "kick"); len(found) != 0 {
		t.Fatal("a disabled source must not be listed")
	}
	if _, problems := c.search(context.Background(), []Source{{URL: ts.URL + "/v2.json", Tier: TierCommunity, Enabled: true}}, ""); len(problems) != 1 || problems[0].Code != IndexInvalid {
		t.Fatalf("an unknown index version must be reported: %+v", problems)
	}
	missing := Source{URL: ts.URL + "/missing.json", Tier: TierOfficial, Enabled: true}
	if _, problems := c.search(context.Background(), []Source{missing}, ""); len(problems) != 1 ||
		problems[0].Code != IndexNotFound || problems[0].Status != http.StatusNotFound || problems[0].Tier != TierOfficial {
		t.Fatalf("a missing index must be reported by code: %+v", problems)
	}
}
