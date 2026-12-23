package books

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Keys are the synced fields, in memo order.
var Keys = []string{"title", "authors", "year", "isbn", "owned", "status", "rating", "started", "finished", "notes"}

// Fields maps a key to its text value. An absent status or owned key means
// the memo does not say, so the current value is kept.
type Fields map[string]string

var (
	fieldRe = regexp.MustCompile(`(?i)^\s*\*{0,2}\s*(isbn|owned|status|rating|started|finished)\s*\*{0,2}\s*:\s*\*{0,2}\s*(.*?)\s*$`)
	notesRe = regexp.MustCompile(`(?i)^\s*###\s+notes\s*$`)
	yearRe  = regexp.MustCompile(`^(?:(.*?)\s*·\s*)?(\d{4})$`)
	tagsRe  = regexp.MustCompile(`^\s*(#[^\s#]+\s*)+$`)
)

type layout struct {
	lines                     []string
	title, by, notes, tagLine int // line numbers, -1 if absent
	fields                    map[string]int
}

func scan(content string) layout {
	l := layout{lines: strings.Split(strings.TrimRight(strings.ReplaceAll(content, "\r\n", "\n"), "\n "), "\n"),
		title: -1, by: -1, notes: -1, tagLine: -1, fields: map[string]int{}}
	if n := len(l.lines) - 1; tagsRe.MatchString(l.lines[n]) {
		l.tagLine = n
	}
	for i, s := range l.lines {
		t := strings.TrimSpace(s)
		if l.title < 0 {
			if strings.HasPrefix(t, "## ") {
				l.title = i
			}
			continue
		}
		if notesRe.MatchString(s) {
			l.notes = i
			break
		}
		if m := fieldRe.FindStringSubmatch(s); m != nil {
			l.fields[strings.ToLower(m[1])] = i
		} else if i == l.title+1 && t != "" && i != l.tagLine && !strings.ContainsAny(t[:1], "#!*") {
			l.by = i
		}
	}
	return l
}

func (l layout) end() int {
	if l.tagLine >= 0 {
		return l.tagLine
	}
	return len(l.lines)
}

// Parse reads a book memo. base is the last synced state, used to decide
// whether a status or owned line, or its tag, is the newer one.
func Parse(content string, base Fields) (Fields, error) {
	l := scan(content)
	if l.title < 0 {
		return nil, errors.New("the title line (## Title) is missing")
	}
	f := Fields{"title": strings.TrimSpace(strings.TrimSpace(l.lines[l.title])[3:]), "authors": "", "year": "",
		"isbn": "", "rating": "", "started": "", "finished": "", "notes": ""}
	if l.by >= 0 {
		f["authors"] = strings.TrimSpace(l.lines[l.by])
		if m := yearRe.FindStringSubmatch(f["authors"]); m != nil {
			f["authors"], f["year"] = m[1], m[2]
		}
	}
	for k, i := range l.fields {
		f[k] = fieldRe.FindStringSubmatch(l.lines[i])[2]
	}
	if l.notes >= 0 && l.notes+1 < l.end() {
		f["notes"] = strings.TrimSpace(strings.Join(l.lines[l.notes+1:l.end()], "\n"))
	}
	if v, ok := f["status"]; ok {
		f["status"] = strings.ToLower(v)
	}
	if v, ok := f["owned"]; ok {
		f["owned"] = strings.ToLower(v)
	}
	if l.tagLine >= 0 {
		tags := strings.Fields(strings.ToLower(l.lines[l.tagLine]))
		for _, s := range Statuses {
			if !slices.Contains(tags, "#"+s) {
				continue
			}
			f["statusTag"] = s
			if s != base["statusTag"] && s != base["status"] && (f["status"] == base["status"] || f["status"] == "") {
				f["status"] = s
			}
		}
		if slices.Contains(tags, "#book") {
			tag := "no"
			if slices.Contains(tags, "#owned") {
				tag = "yes"
			}
			f["ownedTag"] = tag
			if tag != base["ownedTag"] && tag != base["owned"] && (f["owned"] == base["owned"] || f["owned"] == "") {
				f["owned"] = tag
			}
		}
	}
	if r := f["rating"]; r != "" {
		if n := utf8.RuneCountInString(r); strings.Trim(r, "★") == "" {
			f["rating"] = strconv.Itoa(n)
		}
	}
	return f, f.Validate()
}

func (f Fields) Validate() error {
	switch {
	case f["title"] == "" || len(f["title"]) > 500:
		return errors.New("the title is empty or too long")
	case len(f["authors"]) > 1024 || len(f["isbn"]) > 20 || len(f["notes"]) > 100<<10:
		return errors.New("a field is too long")
	}
	if v, ok := f["status"]; ok && !slices.Contains(Statuses, v) {
		return errors.New("status must be one of: " + strings.Join(Statuses, ", "))
	}
	if v, ok := f["owned"]; ok && v != "yes" && v != "no" {
		return errors.New("owned must be Yes or No")
	}
	if !slices.Contains([]string{"", "1", "2", "3", "4", "5"}, f["rating"]) {
		return errors.New("rating must be 1 to 5")
	}
	for _, k := range []string{"started", "finished"} {
		if _, err := time.Parse(time.DateOnly, f[k]); f[k] != "" && err != nil {
			return errors.New(k + " must be a date like 2026-12-31")
		}
	}
	if f["started"] != "" && f["finished"] != "" && f["finished"] < f["started"] {
		return errors.New("finished is before started")
	}
	return nil
}

func (b Book) Fields() Fields {
	num := func(n int) string {
		if n == 0 {
			return ""
		}
		return strconv.Itoa(n)
	}
	owned := "no"
	if b.Owned {
		owned = "yes"
	}
	return Fields{"title": b.Title, "authors": b.Authors, "year": num(b.Year), "isbn": b.ISBN, "owned": owned,
		"status": b.Status, "rating": num(b.Rating), "started": b.StartedOn, "finished": b.FinishedOn,
		"notes": strings.TrimSpace(b.Notes)}
}

func (b *Book) Apply(f Fields) {
	if f["status"] != b.Status {
		b.PreviousStatus = b.Status
	}
	b.Title, b.Authors, b.ISBN, b.Status = f["title"], f["authors"], f["isbn"], f["status"]
	b.Year, _ = strconv.Atoi(f["year"])
	b.Rating, _ = strconv.Atoi(f["rating"])
	b.Owned = f["owned"] == "yes"
	b.StartedOn, b.FinishedOn, b.Notes = f["started"], f["finished"], f["notes"]
}

type Conflict struct{ Field, Local, Remote string }

// Merge is a field by field three-way merge. A conflicted field keeps the
// local value until the user chooses.
func Merge(base, local, remote Fields) (Fields, []Conflict) {
	out, conflicts := Fields{}, []Conflict(nil)
	for _, k := range Keys {
		r, ok := remote[k]
		if !ok {
			r = base[k]
		}
		switch l := local[k]; {
		case l == r || r == base[k]:
			out[k] = l
		case l == base[k]:
			out[k] = r
		default:
			out[k] = l
			conflicts = append(conflicts, Conflict{k, l, r})
		}
	}
	return out, conflicts
}
