package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

type seenTripper struct{ hosts []string }

func (s *seenTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	s.hosts = append(s.hosts, r.URL.Hostname())
	return nil, errors.New("stop")
}

func TestGooglevideoLeavesThroughTheYoutubeProxy(t *testing.T) {
	direct, youtube := &seenTripper{}, &seenTripper{}
	rt := googlevideoEgress{direct: direct, youtube: youtube}
	for _, raw := range []string{"https://rr5---sn-x.googlevideo.com/videoplayback", "https://i.ytimg.com/vi/a/hq.jpg"} {
		u, _ := url.Parse(raw)
		_, _ = rt.RoundTrip(&http.Request{URL: u})
	}
	if len(youtube.hosts) != 1 || youtube.hosts[0] != "rr5---sn-x.googlevideo.com" {
		t.Fatalf("youtube egress got %v", youtube.hosts)
	}
	if len(direct.hosts) != 1 || direct.hosts[0] != "i.ytimg.com" {
		t.Fatalf("direct got %v", direct.hosts)
	}
}

func TestNoYoutubeProxyKeepsTheDirectTransport(t *testing.T) {
	direct := &seenTripper{}
	if withYoutubeEgress(direct, "") != http.RoundTripper(direct) {
		t.Fatal("an empty proxy must keep the direct transport")
	}
}

func TestGooglevideoSegmentReachesTheConfiguredProxy(t *testing.T) {
	var connect string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connect = r.Method + " " + r.Host
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer proxy.Close()
	client := newProxyClient(proxy.URL)
	_, _ = client.Get("https://rr5---sn-x.googlevideo.com/videoplayback")
	if connect != "CONNECT rr5---sn-x.googlevideo.com:443" {
		t.Fatalf("proxy saw %q", connect)
	}
}
