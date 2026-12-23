package stats

import (
	"testing"

	"memos-book-club/internal/books"
)

func TestCompute(t *testing.T) {
	s := Compute([]books.Book{
		{Status: "finished", Rating: 4, Owned: true, StartedOn: "2026-01-01", FinishedOn: "2026-01-11"},
		{Status: "finished", FinishedOn: "2025-05-05"},
		{Status: "to-read", Owned: true},
	})
	if s.Owned != 2 || s.OwnedUnread != 1 || s.AvgDays != 10 || s.AvgRating != 4 || s.Years[0].Label != "2026" {
		t.Fatalf("%+v", s)
	}
}
