package api

import (
	"encoding/binary"
	"strings"
	"testing"
)

func TestSidxTimelineReadsDurations(t *testing.T) {
	box := sidxBox(0, 0, 100, 200)
	binary.BigEndian.PutUint32(box[36:], 32000)
	binary.BigEndian.PutUint32(box[48:], 8000)
	h := append(make([]byte, 50), box...)
	parts := sidxTimeline(h, 50)
	if len(parts) != 2 {
		t.Fatalf("got %v", parts)
	}
	end := int64(50 + len(box))
	if parts[0] != (sidxPart{end, end + 99, 2}) || parts[1] != (sidxPart{end + 100, end + 299, 0.5}) {
		t.Fatalf("got %v", parts)
	}
}

func TestAudioPlaylistListsByteRanges(t *testing.T) {
	got := audioPlaylist("source?token=a", 799, []sidxPart{{900, 1899, 9.98}, {1900, 2399, 4.5}})
	want := []string{
		"#EXT-X-TARGETDURATION:10",
		"#EXT-X-PLAYLIST-TYPE:VOD",
		`#EXT-X-MAP:URI="source?token=a",BYTERANGE="800@0"`,
		"#EXTINF:9.980,\n#EXT-X-BYTERANGE:1000@900\nsource?token=a",
		"#EXTINF:4.500,\n#EXT-X-BYTERANGE:500@1900\nsource?token=a",
	}
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Fatalf("missing %q in\n%s", w, got)
		}
	}
	if !strings.HasPrefix(got, "#EXTM3U\n") || !strings.HasSuffix(got, "#EXT-X-ENDLIST\n") {
		t.Fatalf("bad framing:\n%s", got)
	}
}
