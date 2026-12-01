package api

import "typetype.dev/server/internal/youtube"

// limitChannel is ChannelResponse.limitFocusArchive: an entertainment channel lists only the videos of the archive
// window, with no further page once newest-first paging reaches it; under strict Focus a channel outside the study
// group lists nothing and says why.
func (p *focusProfile) limitChannel(ch youtube.Channel, channelURL string, newestFirst bool) youtube.Channel {
	if p == nil {
		return ch
	}
	resolved := ""
	entertainment := p.isEntertainment(channelURL)
	for _, v := range ch.Videos {
		if resolved == "" && v.UploaderURL != "" {
			resolved = v.UploaderURL
		}
		entertainment = entertainment || p.isEntertainment(v.UploaderURL)
	}
	if entertainment {
		recent := make([]youtube.VideoItem, 0, len(ch.Videos))
		for _, v := range ch.Videos {
			if p.withinArchive(published(v)) {
				recent = append(recent, v)
			}
		}
		if newestFirst && len(recent) < len(ch.Videos) {
			ch.NextPage = nil
		}
		days := p.archiveDays
		ch.Videos, ch.FocusArchiveDays = recent, &days
		return ch
	}
	if !p.strict || p.isStudy(channelURL) || p.isStudy(resolved) {
		return ch
	}
	unlock, pending := p.pending[channelKey(channelURL)]
	if !pending && resolved != "" {
		unlock, pending = p.pending[channelKey(resolved)]
	}
	code := "focus_channel_blocked"
	if pending {
		code, ch.FocusStudyUnlockAt = "focus_study_pending", &unlock
	}
	ch.Videos, ch.NextPage, ch.FocusBlocked, ch.FocusBlockCode = []youtube.VideoItem{}, nil, true, &code
	return ch
}

// newestFirst is ChannelRoutes' isNewestFirst: the default order and "latest" list the newest videos first.
func newestFirst(sort string) bool { return sort == "" || sort == "latest" }
