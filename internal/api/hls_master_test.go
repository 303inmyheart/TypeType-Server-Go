package api

import (
	"strings"
	"testing"
)

func TestHLSMasterJoinsVideoAndAudioPlaylists(t *testing.T) {
	low, high := int64(64), int64(192)
	resp := &streamResponse{
		VideoOnlyStreams: []videoStream{
			{URL: "/media/m1_low", Resolution: "360p", DeliveryMethod: "hls"},
			{URL: "/media/m1_high", Resolution: "720p", DeliveryMethod: "hls"},
			{URL: "/media/m1_direct", Resolution: "1080p", DeliveryMethod: "progressive"},
		},
		AudioStreams: []audioStream{{URL: "/media/m1_a64", Bitrate: &low}, {URL: "/media/m1_a192", Bitrate: &high}},
	}
	master, ok := buildHLSMaster(resp)
	if !ok {
		t.Fatal("no master")
	}
	want := "#EXTM3U\n#EXT-X-VERSION:6\n#EXT-X-INDEPENDENT-SEGMENTS\n" +
		"#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"audio\",NAME=\"audio\",DEFAULT=YES,AUTOSELECT=YES,URI=\"../media/m1_a192\"\n" +
		"#EXT-X-STREAM-INF:BANDWIDTH=2880000,AUDIO=\"audio\"\n../media/m1_high\n" +
		"#EXT-X-STREAM-INF:BANDWIDTH=1440000,AUDIO=\"audio\"\n../media/m1_low\n"
	if master != want {
		t.Fatalf("master:\n%s\nwant:\n%s", master, want)
	}
	if strings.Contains(master, "m1_direct") {
		t.Fatal("a direct stream is not an HLS variant")
	}
	if _, ok := buildHLSMaster(&streamResponse{VideoOnlyStreams: []videoStream{{URL: "/media/x", DeliveryMethod: "progressive"}}}); ok {
		t.Fatal("no HLS video must give no master")
	}
}
