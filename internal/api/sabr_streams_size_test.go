package api

import (
	"encoding/json"
	"testing"

	"typetype.dev/server/internal/sabr"
)

func TestSabrStreamsCarryTheFormatSize(t *testing.T) {
	var formats []sabr.Format
	raw := `[{"itag":137,"mimeType":"video/mp4; codecs=\"avc1.640028\"","width":1920,"height":804,"contentLength":"76010855"},
		{"itag":140,"mimeType":"audio/mp4; codecs=\"mp4a.40.2\"","contentLength":"7512345"}]`
	if err := json.Unmarshal([]byte(raw), &formats); err != nil {
		t.Fatal(err)
	}
	vs, as := sabrStreams("v", &sabr.Info{Formats: formats})
	if len(vs) != 1 || vs[0].ContentLength != 76010855 {
		t.Fatalf("video streams %+v", vs)
	}
	if len(as) != 1 || as[0].ContentLength != 7512345 {
		t.Fatalf("audio streams %+v", as)
	}
}
