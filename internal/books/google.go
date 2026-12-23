package books

import (
	"context"
	"net/url"
	"strconv"
)

// google is the fallback when Open Library has no match or is down. It gives
// no covers: its image host is not on the allowlist.
func (o *OpenLibrary) google(ctx context.Context, q, isbn string) ([]Book, error) {
	v := url.Values{"q": {q}, "maxResults": {"8"}}
	if o.GoogleKey != "" {
		v.Set("key", o.GoogleKey)
	}
	var out struct {
		Items []struct {
			Info struct {
				Title     string   `json:"title"`
				Authors   []string `json:"authors"`
				Published string   `json:"publishedDate"`
			} `json:"volumeInfo"`
		} `json:"items"`
	}
	if err := o.getJSON(ctx, "https://www.googleapis.com/books/v1/volumes?"+v.Encode(), &out); err != nil {
		return nil, err
	}
	var res []Book
	for _, item := range out.Items {
		b := Book{Title: item.Info.Title, ISBN: isbn}
		if len(item.Info.Authors) > 0 {
			b.Authors = item.Info.Authors[0]
		}
		if len(item.Info.Published) >= 4 {
			b.Year, _ = strconv.Atoi(item.Info.Published[:4])
		}
		res = append(res, b)
	}
	return res, nil
}
