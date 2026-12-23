package books

import (
	"maps"
	"strings"
	"testing"
)

var sample = Book{Title: "Piranesi", Authors: "Susanna Clarke", Year: 2020, ISBN: "9781635575637", Status: "reading",
	Owned: true, Rating: 4, StartedOn: "2026-12-01", Notes: "Good.\n\nMore."}

func TestRoundTrip(t *testing.T) {
	memo := Memo(sample)
	f, err := Parse(memo, sample.Fields())
	if err != nil || !maps.Equal(values(f), sample.Fields()) {
		t.Fatalf("%v %v", f, err)
	}
	if got := Patch(memo, f); got != memo {
		t.Fatalf("patch changed an unchanged memo:\n%q\n%q", memo, got)
	}
}

func TestPatchKeepsExtrasAndRemovals(t *testing.T) {
	base := sample.Fields()
	edited := strings.Replace(Memo(sample), "**Rating:** ★★★★\n", "Lent to Sam\n", 1) + ""
	edited = strings.Replace(edited, "#owned", "#owned #fantasy", 1)
	remote, err := Parse(edited, base)
	if err != nil || remote["rating"] != "" {
		t.Fatal(remote, err)
	}
	local := maps.Clone(base)
	local["status"], local["finished"] = "finished", "2026-12-20"
	merged, c := Merge(base, local, remote)
	if len(c) != 0 || merged["rating"] != "" {
		t.Fatal(merged, c)
	}
	out := Patch(edited, merged)
	got, err := Parse(out, merged)
	if err != nil || !maps.Equal(values(got), values(merged)) || !strings.Contains(out, "Lent to Sam") || !strings.Contains(out, "#fantasy") {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestConflictTagAndInvalid(t *testing.T) {
	base := sample.Fields()
	local, remote := maps.Clone(base), maps.Clone(base)
	local["rating"], remote["rating"] = "5", "2"
	if _, c := Merge(base, local, remote); len(c) != 1 || c[0].Field != "rating" {
		t.Fatal(c)
	}
	tagged := strings.Replace(Memo(sample), "#reading", "#dropped", 1)
	f, err := Parse(tagged, base)
	if err != nil || f["status"] != "dropped" {
		t.Fatal(f, err)
	}
	if !strings.Contains(Patch(tagged, f), "**Status:** dropped") {
		t.Fatal("status line not fixed")
	}
	if _, err := Parse("no title", base); err == nil {
		t.Fatal("want error")
	}
}

// values drops the raw tag keys, which are not synced fields.
func values(f Fields) Fields {
	out := maps.Clone(f)
	delete(out, "statusTag")
	delete(out, "ownedTag")
	return out
}
