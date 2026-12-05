package api

import (
	"context"
	"net/http"
	"strconv"

	"typetype.dev/server/internal/httpx"
	"typetype.dev/server/internal/plugins"
	"typetype.dev/server/internal/youtube"
)

func pageToken(next string) *string {
	if next == "" {
		return nil
	}
	return &next
}

func (s *Server) pluginSearch(ctx context.Context, p *plugins.Plugin, q, next string) (youtube.SearchPage, *plugins.Error) {
	res, err := p.Search(ctx, q, next)
	if err != nil {
		return youtube.SearchPage{}, err
	}
	page := youtube.SearchPage{Items: s.pluginItems(p, res.Items), NextPage: pageToken(res.NextPage),
		Playlists: []youtube.PlaylistResult{}, Channels: []youtube.ChannelResult{}}
	for _, c := range res.Channels {
		page.Channels = append(page.Channels, youtube.ChannelResult{ID: c.URL, Name: c.Name, URL: c.URL,
			ThumbnailURL: s.media(p, c.AvatarURL), Description: c.Description, SubscriberCount: c.SubscriberCount, IsVerified: c.Verified})
	}
	return page, nil
}

func (s *Server) pluginChannel(ctx context.Context, p *plugins.Plugin, raw, next string) (*youtube.Channel, *plugins.Error) {
	res, err := p.Channel(ctx, raw, next)
	if err != nil {
		return nil, err
	}
	return &youtube.Channel{Name: res.Name, Description: res.Description, AvatarURL: s.media(p, res.AvatarURL),
		BannerURL: s.media(p, res.BannerURL), SubscriberCount: res.SubscriberCount, IsVerified: res.Verified,
		Videos: s.pluginItems(p, res.Videos), NextPage: pageToken(res.NextPage), ID: res.URL}, nil
}

func (s *Server) pluginComments(ctx context.Context, p *plugins.Plugin, raw, next string) (*youtube.CommentsPage, *plugins.Error) {
	res, err := p.Comments(ctx, raw, next)
	if err != nil {
		return nil, err
	}
	out := &youtube.CommentsPage{Comments: make([]youtube.Comment, 0, len(res.Comments)), NextPage: pageToken(res.NextPage),
		CommentsDisabled: res.Disabled}
	for _, c := range res.Comments {
		cm := youtube.Comment{ID: c.ID, Text: c.Text, Author: c.AuthorName, AuthorURL: c.AuthorURL,
			AuthorAvatarURL: s.media(p, c.AuthorAvatarURL), LikeCount: c.LikeCount, IsPinned: c.Pinned, ReplyCount: c.ReplyCount}
		if c.PublishedAt > 0 {
			at := c.PublishedAt
			cm.PublishedAt = &at
		}
		out.Comments = append(out.Comments, cm)
	}
	return out, nil
}

// pluginService reads a plugin service id from the service parameter. isPlugin is true for any plugin id; p is nil
// when that plugin is not in service, and the error is already written.
func (s *Server) pluginService(w http.ResponseWriter, r *http.Request) (p *plugins.Plugin, isPlugin bool) {
	id, err := strconv.Atoi(r.URL.Query().Get("service"))
	if err != nil || id < plugins.FirstServiceID {
		return nil, false
	}
	if p = s.plugins.ByService(id); p == nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]any{"error": plugins.CodeDisabled, "code": plugins.CodeDisabled,
			"source": plugins.SourcePlugin, "retryable": false, "requestId": httpx.RequestID(r.Context())})
	}
	return p, true
}

func (s *Server) writePluginSearch(w http.ResponseWriter, r *http.Request, user string, p *plugins.Plugin, q string) {
	page, err := s.pluginSearch(r.Context(), p, q, r.URL.Query().Get("nextpage"))
	if err != nil {
		pluginError(w, r, err)
		return
	}
	s.filterSearchPage(r, user, &page)
	httpx.JSON(w, http.StatusOK, page)
}

func (s *Server) writePluginTrending(w http.ResponseWriter, r *http.Request, user string, p *plugins.Plugin) {
	res, err := p.Trending(r.Context(), "")
	if err != nil {
		pluginError(w, r, err)
		return
	}
	page := youtube.SearchPage{Items: s.pluginItems(p, res.Items)}
	s.filterSearchPage(r, user, &page)
	httpx.JSON(w, http.StatusOK, page.Items)
}

// writePluginHome answers the home page of a plugin service: plugins have no recommendations, so their home is their
// trending page, in the shape of a single recommendation page.
func (s *Server) writePluginHome(w http.ResponseWriter, r *http.Request, user string, p *plugins.Plugin) {
	res, err := p.Trending(r.Context(), "")
	if err != nil {
		pluginError(w, r, err)
		return
	}
	page := youtube.SearchPage{Items: s.pluginItems(p, res.Items)}
	s.filterSearchPage(r, user, &page)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": page.Items, "nextCursor": nil, "hasMore": false})
}
