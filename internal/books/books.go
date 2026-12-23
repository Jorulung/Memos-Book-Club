// Package books holds ISBN checks, memo formatting and book lookup.
package books

import (
	"fmt"
	"strings"
)

var Statuses = []string{"to-read", "reading", "finished", "dropped"}

type Book struct {
	ID                           int64
	ISBN, Title, Authors         string
	Year, Rating                 int
	Owned                        bool
	Status, PreviousStatus       string
	StartedOn, FinishedOn, Notes string
	MemoID, MemoName             string
	CoverURL                     string
	SyncedContent, SyncState     string
}

// CleanISBN strips separators and reports whether the checksum is valid.
func CleanISBN(s string) (string, bool) {
	s = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(s))
	sum := 0
	for i, c := range s {
		d := int(c - '0')
		if c == 'X' && len(s) == 10 && i == 9 {
			d = 10
		} else if d < 0 || d > 9 {
			return s, false
		}
		switch {
		case len(s) == 10:
			sum += d * (10 - i)
		case i%2 == 1:
			sum += 3 * d
		default:
			sum += d
		}
	}
	switch len(s) {
	case 10:
		return s, sum%11 == 0
	case 13:
		return s, sum%10 == 0 && (strings.HasPrefix(s, "978") || strings.HasPrefix(s, "979"))
	}
	return s, false
}

// Memo renders a book as Markdown, omitting empty fields.
func Memo(b Book) string {
	var w strings.Builder
	fmt.Fprintf(&w, "## %s\n", b.Title)
	by := b.Authors
	if b.Year > 0 {
		by = strings.TrimPrefix(fmt.Sprintf("%s · %d", by, b.Year), " · ")
	}
	if by != "" {
		w.WriteString(by + "\n")
	}
	w.WriteString("\n")
	field := func(k, v string) {
		if v != "" {
			fmt.Fprintf(&w, "**%s:** %s\n", k, v)
		}
	}
	owned, tag := "No", ""
	if b.Owned {
		owned, tag = "Yes", " #owned"
	}
	field("ISBN", b.ISBN)
	field("Owned", owned)
	field("Status", b.Status)
	field("Rating", strings.Repeat("★", b.Rating))
	field("Started", b.StartedOn)
	field("Finished", b.FinishedOn)
	if b.CoverURL != "" {
		fmt.Fprintf(&w, "\n![cover](%s)\n", b.CoverURL)
	}
	if b.Notes != "" {
		fmt.Fprintf(&w, "\n### Notes\n%s\n", b.Notes)
	}
	fmt.Fprintf(&w, "\n#book #%s%s\n", b.Status, tag)
	return w.String()
}
