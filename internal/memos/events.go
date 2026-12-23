package memos

import (
	"bufio"
	"context"
	"net/http"
	"strings"
)

// Events listens to the Memos live stream until ctx ends or the stream drops.
// onConnect runs once the stream is open; onChange for each memo change. The
// event does not say which memo changed.
func (c *Client) Events(ctx context.Context, token string, onConnect, onChange func()) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/sse", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "text/event-stream")
	// The stream stays open, so it has no overall timeout.
	hc := &http.Client{Transport: c.http.Transport, CheckRedirect: c.http.CheckRedirect}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if resp.StatusCode != http.StatusOK {
		return &ErrStatus{Code: resp.StatusCode}
	}
	onConnect()
	lines := bufio.NewScanner(resp.Body)
	for lines.Scan() {
		data, ok := strings.CutPrefix(lines.Text(), "data:")
		if ok && strings.Contains(data, `"memo.changed"`) {
			onChange()
		}
	}
	return lines.Err()
}
