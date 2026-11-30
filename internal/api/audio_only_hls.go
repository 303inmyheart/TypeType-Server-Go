package api

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// audioHLS lists a segmented progressive track as an fMP4 HLS playlist over byte ranges of its source. iOS Safari
// keeps HLS audio playing in the background and on the lock screen, where it stops a progressive file.
func (s *Server) audioHLS(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("token")
	if raw == "" {
		plain(w, r, http.StatusBadRequest, "Missing 'token' parameter")
		return
	}
	if _, msg := s.verifyAudioToken(raw); msg != "" {
		plain(w, r, http.StatusUnauthorized, msg)
		return
	}
	v, ok, err := s.Cache.Get(r.Context(), sourceKey(raw))
	var e audioSourceEntry
	if err != nil || !ok || json.Unmarshal([]byte(v), &e) != nil || !strings.HasPrefix(e.Path, "/media/") || e.IndexEnd <= 0 {
		plain(w, r, http.StatusUnauthorized, "Audio-only token expired")
		return
	}
	c := &captured{header: http.Header{}}
	sub := r.Clone(r.Context())
	sub.URL = &url.URL{Path: e.Path}
	sub.SetPathValue("handle", strings.TrimPrefix(e.Path, "/media/"))
	sub.Header.Set("Range", "bytes=0-"+strconv.FormatInt(e.IndexEnd, 10))
	s.serveMedia(c, sub)
	parts := sidxTimeline(c.body.Bytes(), e.IndexStart)
	if c.status/100 != 2 || parts == nil {
		plain(w, r, http.StatusBadGateway, "The audio index could not be read")
		return
	}
	w.Header().Set("Content-Type", hlsMime)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, audioPlaylist("source?token="+url.QueryEscape(raw), e.InitEnd, parts))
}

func audioPlaylist(uri string, initEnd int64, parts []sidxPart) string {
	target := 1
	for _, p := range parts {
		target = max(target, int(math.Ceil(p.seconds)))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:0\n", target)
	b.WriteString("#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-INDEPENDENT-SEGMENTS\n")
	fmt.Fprintf(&b, "#EXT-X-MAP:URI=\"%s\",BYTERANGE=\"%d@0\"\n", uri, initEnd+1)
	for _, p := range parts {
		fmt.Fprintf(&b, "#EXTINF:%.3f,\n#EXT-X-BYTERANGE:%d@%d\n%s\n", p.seconds, p.end-p.start+1, p.start, uri)
	}
	b.WriteString("#EXT-X-ENDLIST\n")
	return b.String()
}
