package books

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
)

var workRe = regexp.MustCompile(`^/works/OL\d+W$`)

// Synopsis returns Open Library's description of a book, or "" if it has none.
func (o *OpenLibrary) Synopsis(ctx context.Context, b Book) (string, error) {
	q := strings.TrimSpace(b.Title + " " + b.Authors)
	if b.ISBN != "" {
		q = "isbn:" + b.ISBN
	}
	var found struct {
		Docs []struct {
			Key string `json:"key"`
		} `json:"docs"`
	}
	v := url.Values{"q": {q}, "limit": {"1"}, "fields": {"key"}}
	if err := o.getJSON(ctx, "https://openlibrary.org/search.json?"+v.Encode(), &found); err != nil {
		return "", err
	}
	if len(found.Docs) == 0 || !workRe.MatchString(found.Docs[0].Key) {
		return "", nil
	}
	var work struct {
		Description json.RawMessage `json:"description"`
	}
	if err := o.getJSON(ctx, "https://openlibrary.org"+found.Docs[0].Key+".json", &work); err != nil {
		return "", err
	}
	// Either plain text or {"value": text}.
	var text string
	if json.Unmarshal(work.Description, &text) != nil {
		var wrapped struct{ Value string }
		_ = json.Unmarshal(work.Description, &wrapped)
		text = wrapped.Value
	}
	text, _, _ = strings.Cut(text, "----------") // link lists follow this
	return strings.TrimSpace(text), nil
}
