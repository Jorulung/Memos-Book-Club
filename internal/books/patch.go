package books

import (
	"slices"
	"strconv"
	"strings"
)

var labels = map[string]string{"isbn": "ISBN", "owned": "Owned", "status": "Status", "rating": "Rating", "started": "Started", "finished": "Finished"}

// Patch changes only the lines of a memo that disagree with want, keeping
// the user's extra text and tags.
func Patch(content string, want Fields) string {
	l := scan(content)
	if l.title < 0 {
		return content
	}
	have, _ := Parse(content, nil)
	lines := slices.Clone(l.lines)
	drop := map[int]bool{}
	added := []string{}
	if have["title"] != want["title"] {
		lines[l.title] = "## " + want["title"]
	}
	by := want["authors"]
	if want["year"] != "" {
		by = strings.TrimPrefix(by+" · "+want["year"], " · ")
	}
	if have["authors"] != want["authors"] || have["year"] != want["year"] {
		switch {
		case l.by < 0:
			lines[l.title] += "\n" + by
		case by == "":
			drop[l.by] = true
		default:
			lines[l.by] = by
		}
	}
	for _, k := range Keys {
		label, ok := labels[k]
		if !ok {
			continue
		}
		v := want[k]
		switch {
		case v == "":
		case k == "rating":
			n, _ := strconv.Atoi(v)
			v = strings.Repeat("★", n)
		case k == "owned":
			v = strings.ToUpper(v[:1]) + v[1:]
		}
		i, exists := l.fields[k]
		line := "**" + label + ":** " + v
		// Compare the line itself, so a line that lags behind its tag is fixed.
		same := exists && strings.EqualFold(fieldRe.FindStringSubmatch(lines[i])[2], v)
		if k == "rating" && have[k] == want[k] {
			same = true
		}
		switch {
		case exists && v == "":
			drop[i] = true
		case exists && !same:
			lines[i] = line
		case !exists && v != "":
			added = append(added, line)
		}
	}
	end := l.end()
	head := end
	if l.notes >= 0 {
		head = l.notes
	}
	var out []string
	for i := range head {
		if !drop[i] {
			out = append(out, lines[i])
		}
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	at := len(out)
	for i, s := range out {
		if fieldRe.MatchString(s) {
			at = i + 1
		}
	}
	out = slices.Insert(out, at, added...)
	switch {
	case have["notes"] == want["notes"] && l.notes >= 0:
		out = append(append(out, ""), lines[l.notes:end]...)
	case want["notes"] != "":
		out = append(out, "", "### Notes", want["notes"], "")
	default:
		out = append(out, "")
	}
	tags := []string{}
	if l.tagLine >= 0 {
		tags = strings.Fields(lines[l.tagLine])
	}
	tags = slices.DeleteFunc(tags, func(t string) bool {
		t = strings.ToLower(t[1:])
		return t == "book" || t == "owned" || slices.Contains(Statuses, t)
	})
	ours := []string{"#book", "#" + want["status"]}
	if want["owned"] == "yes" {
		ours = append(ours, "#owned")
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(append(out, "", strings.Join(append(ours, tags...), " ")), "\n") + "\n"
}

// Rebase sets a synced snapshot to want but keeps the tag line last seen in
// tagsFrom, so an old tag is not later mistaken for a new edit.
func Rebase(content string, want Fields, tagsFrom string) string {
	out, seen := scan(Patch(content, want)), scan(tagsFrom)
	if out.tagLine >= 0 && seen.tagLine >= 0 {
		out.lines[out.tagLine] = seen.lines[seen.tagLine]
	}
	return strings.Join(out.lines, "\n") + "\n"
}

// TagsAgree reports whether the memo's tags match its fields.
func TagsAgree(f Fields) bool {
	return (f["statusTag"] == "" || f["statusTag"] == f["status"]) && (f["ownedTag"] == "" || f["ownedTag"] == f["owned"])
}
