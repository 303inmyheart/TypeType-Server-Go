package plugins

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	maxTitle       = 300
	maxName        = 200
	maxShort       = 1000
	maxDescription = 20000
	maxComment     = 10000
	maxPageToken   = 2000
	maxItems       = 100
	maxComments    = 200
	maxFiles       = 64
	maxTags        = 50
	maxURL         = 4096
)

var (
	tagRe   = regexp.MustCompile(`(?s)<(script|style)[^>]*>.*?</(script|style)>|<[^>]*>`)
	breakRe = regexp.MustCompile(`(?i)<br\s*/?>|</p>`)
)

// checker validates a plugin result in place. The first fault wins and names its field, like videos[3].url.
type checker struct {
	p   Policy
	err error
}

func (c *checker) fail(path, format string, args ...any) {
	if c.err == nil {
		c.err = fmt.Errorf("%s: %s", path, fmt.Sprintf(format, args...))
	}
}

func (c *checker) url(path, raw string, required bool, allowed func(string) bool, what string) {
	if raw == "" {
		if required {
			c.fail(path, "required")
		}
		return
	}
	u, err := url.Parse(raw)
	switch {
	case len(raw) > maxURL || err != nil:
		c.fail(path, "malformed URL")
	case u.Scheme != "https":
		c.fail(path, "%q rejected, https required", u.Scheme+":")
	case u.User != nil:
		c.fail(path, "credentials in URL")
	case allowed != nil && !allowed(u.Hostname()):
		c.fail(path, "host %s is not in network.%s", u.Hostname(), what)
	}
}

func (c *checker) text(path string, s *string, limit int, required bool) {
	*s = clean(*s)
	switch {
	case required && strings.TrimSpace(*s) == "":
		c.fail(path, "required")
	case utf8.RuneCountInString(*s) > limit:
		c.fail(path, "over %d characters", limit)
	}
}

func (c *checker) count(path string, n int64) {
	if n < 0 {
		c.fail(path, "negative")
	}
}

func (c *checker) owned(path, raw string, required bool) {
	c.url(path, raw, required, nil, "")
	if raw != "" && c.err == nil && !c.p.OwnsURL(raw) {
		c.fail(path, "host is not in network.urls, the link could not be opened")
	}
}

func (c *checker) item(path string, v *VideoItem) {
	c.owned(path+".url", v.URL, true)
	c.text(path+".title", &v.Title, maxTitle, true)
	c.url(path+".thumbnailUrl", v.ThumbnailURL, false, c.p.AllowsMedia, "media")
	c.text(path+".uploaderName", &v.UploaderName, maxName, false)
	c.owned(path+".uploaderUrl", v.UploaderURL, false)
	c.url(path+".uploaderAvatarUrl", v.UploaderAvatarURL, false, c.p.AllowsMedia, "media")
	c.text(path+".shortDescription", &v.ShortDescription, maxShort, false)
	c.count(path+".durationSeconds", v.DurationSeconds)
	c.count(path+".viewCount", v.ViewCount)
	c.count(path+".publishedAt", v.PublishedAt)
}

func (c *checker) items(path string, list []VideoItem) {
	if len(list) > maxItems {
		c.fail(path, "over %d items", maxItems)
	}
	for i := range list {
		c.item(fmt.Sprintf("%s[%d]", path, i), &list[i])
	}
}

func (c *checker) channelItem(path string, ch *ChannelItem) {
	c.owned(path+".url", ch.URL, true)
	c.text(path+".name", &ch.Name, maxName, true)
	c.url(path+".avatarUrl", ch.AvatarURL, false, c.p.AllowsMedia, "media")
	c.text(path+".description", &ch.Description, maxDescription, false)
	c.count(path+".subscriberCount", ch.SubscriberCount)
}

func (c *checker) page(path, token string) {
	if len(token) > maxPageToken {
		c.fail(path, "over %d characters", maxPageToken)
	}
}

func (c *checker) video(v *Video) {
	c.item("video", &v.VideoItem)
	c.text("video.description", &v.Description, maxDescription, false)
	c.count("video.likeCount", v.LikeCount)
	c.count("video.dislikeCount", v.DislikeCount)
	if len(v.Tags) > maxTags {
		c.fail("video.tags", "over %d tags", maxTags)
	}
	for i := range v.Tags {
		c.text(fmt.Sprintf("video.tags[%d]", i), &v.Tags[i], 100, false)
	}
	c.text("video.category", &v.Category, maxName, false)
	c.text("video.license", &v.License, maxName, false)
	s := &v.Streams
	if s.HLS == "" && s.DASH == "" && len(s.Files) == 0 {
		c.fail("video.streams", "no hls, dash or files")
	}
	c.url("video.streams.hls", s.HLS, false, c.p.AllowsMedia, "media")
	c.url("video.streams.dash", s.DASH, false, c.p.AllowsMedia, "media")
	if len(s.Files) > maxFiles {
		c.fail("video.streams.files", "over %d files", maxFiles)
	}
	for i, f := range s.Files {
		p := fmt.Sprintf("video.streams.files[%d]", i)
		c.url(p+".url", f.URL, true, c.p.AllowsMedia, "media")
		if f.Kind != FileMuxed && f.Kind != FileVideo && f.Kind != FileAudio {
			c.fail(p+".kind", "%q is not muxed, video or audio", f.Kind)
		}
		if !strings.Contains(f.MimeType, "/") {
			c.fail(p+".mimeType", "required, like video/mp4")
		}
	}
	if len(v.Subtitles) > maxFiles {
		c.fail("video.subtitles", "over %d subtitles", maxFiles)
	}
	for i, sub := range v.Subtitles {
		c.url(fmt.Sprintf("video.subtitles[%d].url", i), sub.URL, true, c.p.AllowsMedia, "media")
	}
	c.items("video.related", v.Related)
}

func (c *checker) comments(cp *CommentPage) {
	if len(cp.Comments) > maxComments {
		c.fail("comments", "over %d comments", maxComments)
	}
	for i := range cp.Comments {
		cm := &cp.Comments[i]
		p := fmt.Sprintf("comments[%d]", i)
		c.text(p+".id", &cm.ID, maxName, true)
		c.text(p+".authorName", &cm.AuthorName, maxName, false)
		c.owned(p+".authorUrl", cm.AuthorURL, false)
		c.url(p+".authorAvatarUrl", cm.AuthorAvatarURL, false, c.p.AllowsMedia, "media")
		c.text(p+".text", &cm.Text, maxComment, true)
		c.count(p+".likeCount", cm.LikeCount)
		c.count(p+".replyCount", int64(cm.ReplyCount))
	}
	c.page("nextPage", cp.NextPage)
}

// clean turns any markup into plain text: the apps never render HTML from a plugin.
func clean(s string) string {
	if !strings.ContainsAny(s, "<&") {
		return stripControl(s)
	}
	s = breakRe.ReplaceAllString(s, "\n")
	s = tagRe.ReplaceAllString(s, "")
	return stripControl(html.UnescapeString(s))
}

func stripControl(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\n' && r != '\t' || r == 0x7f || r == utf8.RuneError {
			return -1
		}
		return r
	}, s)
}

// Check validates out, the decoded result of fn.
func check(p Policy, out any) error {
	c := &checker{p: p}
	switch v := out.(type) {
	case *SearchPage:
		c.items("items", v.Items)
		for i := range v.Channels {
			c.channelItem(fmt.Sprintf("channels[%d]", i), &v.Channels[i])
		}
		c.page("nextPage", v.NextPage)
	case *VideoPage:
		c.items("items", v.Items)
		c.page("nextPage", v.NextPage)
	case *Video:
		c.video(v)
	case *Channel:
		c.channelItem("channel", &v.ChannelItem)
		c.url("channel.bannerUrl", v.BannerURL, false, c.p.AllowsMedia, "media")
		c.items("videos", v.Videos)
		c.page("nextPage", v.NextPage)
	case *CommentPage:
		c.comments(v)
	case *Resolved:
		if v.Kind != KindVideo && v.Kind != KindChannel && v.Kind != KindUnknown {
			c.fail("kind", "%q is not video, channel or unknown", v.Kind)
		}
	}
	return c.err
}
