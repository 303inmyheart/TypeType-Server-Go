package api

import (
	"fmt"
	"sort"
	"strings"
)

// buildHLSMaster joins a provider's separate HLS video and audio playlists (NicoNico) into one master playlist, for
// players that open a single address, such as Kodi. The links are relative to /streams/manifest, so they stay under
// whatever prefix the API is served from.
func buildHLSMaster(resp *streamResponse) (string, bool) {
	var videos []videoStream
	for _, v := range resp.VideoOnlyStreams {
		if v.URL != "" && v.DeliveryMethod == "hls" {
			videos = append(videos, v)
		}
	}
	if len(videos) == 0 {
		return "", false
	}
	height := func(v videoStream) int { return streamHeight(v.Height, v.Resolution) }
	sort.SliceStable(videos, func(i, j int) bool { return height(videos[i]) > height(videos[j]) })
	var audio *audioStream
	for i := range resp.AudioStreams {
		if a := &resp.AudioStreams[i]; a.URL != "" && (audio == nil || deref(a.Bitrate) > deref(audio.Bitrate)) {
			audio = a
		}
	}
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:6\n#EXT-X-INDEPENDENT-SEGMENTS\n")
	group := ""
	if audio != nil {
		group = ",AUDIO=\"audio\""
		fmt.Fprintf(&b, "#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"audio\",NAME=\"audio\",DEFAULT=YES,AUTOSELECT=YES,URI=\"%s\"\n",
			besideManifest(audio.URL))
	}
	for _, v := range videos {
		// BANDWIDTH is required; the providers do not give one, and a figure growing with the height keeps the
		// player's order of the variants.
		bw := max(deref(v.Bitrate), int64(height(v))*4000, 1)
		res := ""
		if v.Width > 0 && v.Height > 0 {
			res = fmt.Sprintf(",RESOLUTION=%dx%d", v.Width, v.Height)
		}
		fmt.Fprintf(&b, "#EXT-X-STREAM-INF:BANDWIDTH=%d%s%s\n%s\n", bw, res, group, besideManifest(v.URL))
	}
	return b.String(), true
}

func besideManifest(link string) string {
	if strings.Contains(link, "://") {
		return link
	}
	return "../" + strings.TrimPrefix(link, "/")
}
