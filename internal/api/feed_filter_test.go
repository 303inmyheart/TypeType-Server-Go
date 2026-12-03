package api

import (
	"testing"

	"typetype.dev/server/internal/store"
	"typetype.dev/server/internal/youtube"
)

func TestFeedHidesLiveAndUpcomingStreamsApart(t *testing.T) {
	live := &youtube.VideoItem{IsLive: true, IsLiveContent: true, Duration: -1}
	upcoming := &youtube.VideoItem{IsLiveContent: true, Duration: -1}
	replay := &youtube.VideoItem{IsLiveContent: true, Duration: 5555}
	video := &youtube.VideoItem{Duration: 600}
	cases := []struct {
		name                   string
		hideLive, hideUpcoming bool
		hidden                 []bool
	}{
		{"nothing hidden", false, false, []bool{false, false, false, false}},
		{"upcoming only", false, true, []bool{false, true, false, false}},
		{"live only", true, false, []bool{true, false, false, false}},
		{"both", true, true, []bool{true, true, false, false}},
	}
	for _, c := range cases {
		st := store.Settings{HideSubscriptionLiveStreams: c.hideLive, HideSubscriptionUpcomingStreams: c.hideUpcoming}
		for i, v := range []*youtube.VideoItem{live, upcoming, replay, video} {
			if got := hiddenFromFeed(st, v); got != c.hidden[i] {
				t.Errorf("%s: item %d hidden = %v, want %v", c.name, i, got, c.hidden[i])
			}
		}
	}
}

func TestFeedStillHidesMembersOnlyVideos(t *testing.T) {
	st := store.Settings{HideMembersOnlyContent: true}
	if !hiddenFromFeed(st, &youtube.VideoItem{RequiresMembership: true, Duration: 600}) {
		t.Fatal("a members-only video stayed in the feed")
	}
}
