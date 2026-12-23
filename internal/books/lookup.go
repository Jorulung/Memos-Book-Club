package books

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type OpenLibrary struct {
	hc        *http.Client
	GoogleKey string
}

var coverRe = regexp.MustCompile(`^https://covers\.openlibrary\.org/b/id/\d+-M\.jpg$`)

// CoverURL returns v if it is an Open Library cover address, else "".
func CoverURL(v string) string {
	if coverRe.MatchString(v) {
		return v
	}
	return ""
}

func allowedHost(h, from string) bool {
	if h == "openlibrary.org" || h == "covers.openlibrary.org" || h == "www.googleapis.com" {
		return true
	}
	// Open Library keeps many cover files on the Internet Archive.
	return from == "covers.openlibrary.org" && (h == "archive.org" || strings.HasSuffix(h, ".us.archive.org"))
}

func NewOpenLibrary() *OpenLibrary {
	d := &net.Dialer{Timeout: 5 * time.Second, Control: func(_, addr string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(addr)
		if err != nil || !ap.Addr().IsGlobalUnicast() || ap.Addr().IsPrivate() {
			return errors.New("blocked address")
		}
		return nil
	}}
	return &OpenLibrary{hc: &http.Client{
		Timeout:   10 * time.Second,
		Transport: &http.Transport{DialContext: d.DialContext},
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if r.URL.Scheme != "https" || !allowedHost(r.URL.Host, via[0].URL.Host) || len(via) > 3 {
				return errors.New("blocked redirect")
			}
			return nil
		},
	}}
}

// Search looks up a title, author or ISBN, falling back to Google Books.
func (o *OpenLibrary) Search(ctx context.Context, q string) ([]Book, error) {
	isbn, isISBN := CleanISBN(q)
	if isISBN {
		q = "isbn:" + isbn
	} else {
		isbn = ""
	}
	v := url.Values{"q": {q}, "limit": {"8"}, "fields": {"title,author_name,first_publish_year,cover_i"}}
	var out struct {
		Docs []struct {
			Title   string   `json:"title"`
			Authors []string `json:"author_name"`
			Year    int      `json:"first_publish_year"`
			Cover   int      `json:"cover_i"`
		} `json:"docs"`
	}
	err := o.getJSON(ctx, "https://openlibrary.org/search.json?"+v.Encode(), &out)
	if err != nil || len(out.Docs) == 0 {
		res, gerr := o.google(ctx, q, isbn)
		if gerr != nil && err == nil {
			return nil, nil // Open Library answered: nothing found
		}
		return res, gerr
	}
	var res []Book
	for _, d := range out.Docs {
		b := Book{Title: d.Title, Year: d.Year, ISBN: isbn}
		if len(d.Authors) > 0 {
			b.Authors = d.Authors[0]
		}
		if d.Cover > 0 {
			b.CoverURL = "https://covers.openlibrary.org/b/id/" + strconv.Itoa(d.Cover) + "-M.jpg"
		}
		res = append(res, b)
	}
	return res, nil
}

// Cover downloads an Open Library cover.
func (o *OpenLibrary) Cover(ctx context.Context, address string) ([]byte, error) {
	if CoverURL(address) == "" {
		return nil, errors.New("not a cover address")
	}
	img, err := o.get(ctx, address)
	if err == nil && http.DetectContentType(img) != "image/jpeg" {
		err = errors.New("not a JPEG")
	}
	return img, err
}

func (o *OpenLibrary) get(ctx context.Context, address string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("bad request")
	}
	req.Header.Set("User-Agent", "MemosBookClub/0.1 (self-hosted)")
	resp, err := o.hc.Do(req)
	if err != nil {
		return nil, errors.New("lookup unreachable") // the URL may hold a key
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("lookup failed")
	}
	return io.ReadAll(io.LimitReader(resp.Body, 2<<20))
}

func (o *OpenLibrary) getJSON(ctx context.Context, address string, out any) error {
	body, err := o.get(ctx, address)
	if err != nil {
		return err
	}
	return json.Unmarshal(body, out)
}
