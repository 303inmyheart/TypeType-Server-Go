package api

import (
	"typetype.dev/server/internal/store"
	"typetype.dev/server/internal/youtube"
)

// hiddenFromFeed applies the subscription feed choices: lives running now, streams not started yet, members-only.
func hiddenFromFeed(st store.Settings, v *youtube.VideoItem) bool {
	return st.HideSubscriptionLiveStreams && v.IsLive ||
		st.HideSubscriptionUpcomingStreams && isUpcomingStream(v) ||
		st.HideMembersOnlyContent && v.RequiresMembership
}

// isUpcomingStream is a scheduled live or premiere from a channel live tab: not live yet and without a length.
func isUpcomingStream(v *youtube.VideoItem) bool {
	return v.IsLiveContent && !v.IsLive && v.Duration < 0
}
