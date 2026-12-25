package books

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Info is extra text shown on a book's page.
type Info struct {
	English  string `json:"english,omitempty"` // only if it differs from the title
	Synopsis string `json:"synopsis,omitempty"`
}

var (
	workRe = regexp.MustCompile(`^/works/OL\d+W$`)
	linkRe = regexp.MustCompile(`\[([^\]]*)\](\([^)]*\)|\[\d+\])`)
)

type searchResult struct {
	Docs []struct {
		Key      string `json:"key"`
		Editions struct {
			Docs []struct {
				Title    string   `json:"title"`
				Language []string `json:"language"`
			} `json:"docs"`
		} `json:"editions"`
	} `json:"docs"`
}

func (o *OpenLibrary) search(ctx context.Context, q, fields string) (searchResult, error) {
	var out searchResult
	v := url.Values{"q": {q}, "lang": {"en"}, "limit": {"1"}, "fields": {fields}}
	err := o.getJSON(ctx, "https://openlibrary.org/search.json?"+v.Encode(), &out)
	return out, err
}

// Info finds a book's English title and a synopsis, in English if one exists.
// On error it returns whatever was found before the failure.
func (o *OpenLibrary) Info(ctx context.Context, b Book) (Info, error) {
	var info Info
	q := strings.TrimSpace(b.Title + " " + b.Authors)
	if b.ISBN != "" {
		q = "isbn:" + b.ISBN
	}
	found, err := o.search(ctx, q, "key")
	if err != nil {
		return info, err
	}
	title, work := b.Title, ""
	if len(found.Docs) > 0 && workRe.MatchString(found.Docs[0].Key) {
		work = found.Docs[0].Key
		// Asked by work, so that a foreign ISBN does not limit the editions.
		all, err := o.search(ctx, "key:"+work, "key,editions,editions.title,editions.language")
		if err != nil {
			return info, err
		}
		if len(all.Docs) > 0 && len(all.Docs[0].Editions.Docs) > 0 {
			e := all.Docs[0].Editions.Docs[0]
			if slices.Contains(e.Language, "eng") && e.Title != "" {
				title = e.Title
				if !sameTitle(e.Title, b.Title) {
					info.English = e.Title
				}
			}
		}
	}

	english, googleErr := o.englishSynopsis(ctx, title, b.Authors)
	if english != "" {
		info.Synopsis = english
		return info, nil
	}
	// No English one: use Open Library's, in whatever language it has.
	if work != "" {
		var w struct {
			Description json.RawMessage `json:"description"`
		}
		if err := o.getJSON(ctx, "https://openlibrary.org"+work+".json", &w); err != nil {
			return info, err
		}
		info.Synopsis = plainText(w.Description)
	}
	return info, googleErr
}

func sameTitle(a, b string) bool {
	norm := func(s string) string { return strings.ToLower(strings.ReplaceAll(s, "’", "'")) }
	return norm(a) == norm(b)
}

// plainText reads a description, given as text or {"value": text}, and drops
// its Markdown marks and trailing link lists.
func plainText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) != nil {
		var wrapped struct{ Value string }
		_ = json.Unmarshal(raw, &wrapped)
		text = wrapped.Value
	}
	text, _, _ = strings.Cut(text, "----------")
	text = linkRe.ReplaceAllString(text, "$1")
	return strings.TrimSpace(strings.ReplaceAll(text, "*", ""))
}

func (o *OpenLibrary) englishSynopsis(ctx context.Context, title, author string) (string, error) {
	q := `intitle:"` + title + `"`
	if author != "" {
		q += ` inauthor:"` + author + `"`
	}
	v := url.Values{"q": {q}, "langRestrict": {"en"}, "maxResults": {"5"}}
	key := o.GoogleKey
	if k, _ := ctx.Value(googleKey{}).(string); k != "" {
		key = k
	}
	if key != "" {
		v.Set("key", key)
	}
	var out struct {
		Items []struct {
			Info struct {
				Language    string `json:"language"`
				Description string `json:"description"`
			} `json:"volumeInfo"`
		} `json:"items"`
	}
	if err := o.getJSON(ctx, "https://www.googleapis.com/books/v1/volumes?"+v.Encode(), &out); err != nil {
		// The error text holds the address, and with it the key.
		return "", errors.New("google books request failed")
	}
	for _, item := range out.Items {
		if item.Info.Language == "en" && item.Info.Description != "" {
			return item.Info.Description, nil
		}
	}
	return "", nil
}
