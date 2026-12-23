package books

import (
	"os"
	"strings"
	"testing"
)

func TestWantListGolden(t *testing.T) {
	golden, err := os.ReadFile("../../testdata/want-list-golden.md")
	if err != nil {
		t.Fatal(err)
	}
	got := WantList([]Book{
		{Title: "The Left Hand of Darkness", Authors: "Ursula K. Le Guin", Year: 1969, ISBN: "9780441478125", Status: "to-read"},
		{Title: "Piranesi", Authors: "Susanna Clarke", Year: 2020, ISBN: "9781635575637", Status: "to-read"},
		{Title: "The Dispossessed", Authors: "Ursula K. Le Guin", Year: 1974, ISBN: "9780061054884", Status: "to-read"},
		{Title: "Done", Status: "finished"},
	}, "2026-12-22")
	if got != strings.TrimRight(string(golden), "\n") {
		t.Fatalf("got:\n%s", got)
	}
}
