package memos

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

type Memo struct {
	Name    string `json:"name"`
	Content string `json:"content"`
	Creator string `json:"creator"`
}

func (c *Client) CreateMemo(ctx context.Context, token, id, content, visibility, space string) (*Memo, error) {
	body := map[string]string{"content": content, "visibility": visibility, "space": space}
	var m Memo
	err := c.do(ctx, http.MethodPost, "/api/memos?memoId="+url.QueryEscape(id), token, body, &m)
	return &m, err
}

func (c *Client) GetMemo(ctx context.Context, token, name string) (*Memo, error) {
	var m Memo
	err := c.do(ctx, http.MethodGet, "/api/"+name, token, nil, &m)
	return &m, err
}

func (c *Client) DeleteMemo(ctx context.Context, token, name string) error {
	return c.do(ctx, http.MethodDelete, "/api/"+name, token, nil, nil)
}

// UpdateMemo changes content only, keeping visibility and space.
func (c *Client) UpdateMemo(ctx context.Context, token, name, content string) error {
	return c.do(ctx, http.MethodPatch, "/api/"+name+"?updateMask=content", token, map[string]string{"content": content}, nil)
}

// ListBookMemos returns the user's own #book memos in a space.
func (c *Client) ListBookMemos(ctx context.Context, token, space, creator string) ([]Memo, error) {
	return c.ListTaggedMemos(ctx, token, space, creator, "book")
}

// ListTaggedMemos returns the creator's memos in a space that carry the tag.
func (c *Client) ListTaggedMemos(ctx context.Context, token, space, creator, tag string) ([]Memo, error) {
	q := url.Values{"pageSize": {"100"}, "filter": {`space == ` + strconv.Quote(space) + ` && tags.exists(t, t == ` + strconv.Quote(tag) + `)`}}
	var all []Memo
	for range maxPages {
		var resp struct {
			Memos         []Memo `json:"memos"`
			NextPageToken string `json:"nextPageToken"`
		}
		if err := c.do(ctx, http.MethodGet, "/api/memos?"+q.Encode(), token, nil, &resp); err != nil {
			return nil, err
		}
		for _, m := range resp.Memos {
			if m.Creator == creator {
				all = append(all, m)
			}
		}
		if resp.NextPageToken == "" {
			break
		}
		q.Set("pageToken", resp.NextPageToken)
	}
	return all, nil
}
