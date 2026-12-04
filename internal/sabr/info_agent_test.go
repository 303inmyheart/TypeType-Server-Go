package sabr

import "testing"

func TestSessionPlaysWithTheTokenUserAgent(t *testing.T) {
	in, err := parseSession("v", []byte(`{"serverAbrStreamingUrl":"https://x/videoplayback?cver=2.1","userAgent":"token-agent"}`))
	if err != nil {
		t.Fatal(err)
	}
	if in.UserAgent != "token-agent" {
		t.Fatalf("user agent %q, want the token's", in.UserAgent)
	}
}

func TestSessionKeepsTheDefaultUserAgentWithoutOne(t *testing.T) {
	in, err := parseSession("v", []byte(`{"serverAbrStreamingUrl":"https://x/videoplayback"}`))
	if err != nil {
		t.Fatal(err)
	}
	if in.UserAgent != mwebUA {
		t.Fatalf("user agent %q, want the MWEB default", in.UserAgent)
	}
}
