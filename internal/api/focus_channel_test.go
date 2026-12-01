package api

import (
	"testing"

	"typetype.dev/server/internal/youtube"
)

const (
	funChannel   = "https://www.youtube.com/channel/UCfun"
	studyChannel = "https://www.youtube.com/channel/UCstudy"
	otherChannel = "https://www.youtube.com/channel/UCother"
)

func focusChannelProfile(strict bool) *focusProfile {
	return &focusProfile{
		entertainment: map[string]bool{channelKey(funChannel): true},
		study:         map[string]bool{channelKey(studyChannel): true},
		pending:       map[string]int64{},
		archiveDays:   7,
		archiveCutoff: 1_000,
		strict:        strict,
	}
}

func channelOf(uploader string, publishedAt ...int64) youtube.Channel {
	next := "page-2"
	ch := youtube.Channel{NextPage: &next}
	for _, at := range publishedAt {
		ch.Videos = append(ch.Videos, youtube.VideoItem{URL: "v", UploaderURL: uploader, PublishedAt: &at})
	}
	return ch
}

func TestEntertainmentChannelListsOnlyTheArchiveWindow(t *testing.T) {
	ch := focusChannelProfile(true).limitChannel(channelOf(funChannel, 5_000, 2_000, 500), funChannel, true)
	if len(ch.Videos) != 2 || ch.NextPage != nil || ch.FocusArchiveDays == nil || *ch.FocusArchiveDays != 7 {
		t.Fatalf("got %d videos, next %v, days %v", len(ch.Videos), ch.NextPage, ch.FocusArchiveDays)
	}
}

func TestEntertainmentChannelKeepsPagingWhileStillRecent(t *testing.T) {
	ch := focusChannelProfile(false).limitChannel(channelOf(funChannel, 5_000, 2_000), funChannel, true)
	if len(ch.Videos) != 2 || ch.NextPage == nil {
		t.Fatalf("got %d videos, next %v", len(ch.Videos), ch.NextPage)
	}
}

func TestStrictFocusBlocksChannelsOutsideTheStudyGroup(t *testing.T) {
	ch := focusChannelProfile(true).limitChannel(channelOf(otherChannel, 5_000), otherChannel, true)
	if !ch.FocusBlocked || len(ch.Videos) != 0 || ch.NextPage != nil || *ch.FocusBlockCode != "focus_channel_blocked" {
		t.Fatalf("got blocked=%v videos=%d code=%v", ch.FocusBlocked, len(ch.Videos), ch.FocusBlockCode)
	}
	study := focusChannelProfile(true).limitChannel(channelOf(studyChannel, 5_000), studyChannel, true)
	if study.FocusBlocked || len(study.Videos) != 1 {
		t.Fatalf("study channel was limited")
	}
}

func TestStrictFocusReportsAChannelCoolingOff(t *testing.T) {
	p := focusChannelProfile(true)
	p.pending[channelKey(otherChannel)] = 9_000
	ch := p.limitChannel(channelOf(otherChannel, 5_000), otherChannel, true)
	if *ch.FocusBlockCode != "focus_study_pending" || ch.FocusStudyUnlockAt == nil || *ch.FocusStudyUnlockAt != 9_000 {
		t.Fatalf("got code %v unlock %v", ch.FocusBlockCode, ch.FocusStudyUnlockAt)
	}
}

func TestNoFocusLeavesTheChannelAlone(t *testing.T) {
	var p *focusProfile
	if ch := p.limitChannel(channelOf(otherChannel, 5), otherChannel, true); len(ch.Videos) != 1 || ch.FocusBlocked {
		t.Fatalf("channel changed without Focus")
	}
}
