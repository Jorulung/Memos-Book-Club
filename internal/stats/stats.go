// Package stats computes reading statistics.
package stats

import (
	"slices"
	"time"

	"memos-book-club/internal/books"
)

type Bar struct {
	Label string
	Count int
}

type Stats struct {
	Total, Owned, OwnedUnread int
	Status, Years, Months     []Bar
	Rated, Timed              int
	AvgRating, AvgDays        float64
	Max                       int // largest bar, for scaling
}

func Compute(all []books.Book) Stats {
	s := Stats{Total: len(all), Max: 1}
	status, years, months := map[string]int{}, map[string]int{}, map[string]int{}
	ratings, days := 0, 0.0
	for _, b := range all {
		status[b.Status]++
		if b.Owned {
			s.Owned++
			if b.Status != "finished" {
				s.OwnedUnread++
			}
		}
		if b.Rating > 0 {
			s.Rated++
			ratings += b.Rating
		}
		end, err := time.Parse(time.DateOnly, b.FinishedOn)
		if b.Status != "finished" || err != nil {
			continue
		}
		years[b.FinishedOn[:4]]++
		months[b.FinishedOn[:7]]++
		if start, err := time.Parse(time.DateOnly, b.StartedOn); err == nil && !end.Before(start) {
			s.Timed++
			days += end.Sub(start).Hours() / 24
		}
	}
	if s.Rated > 0 {
		s.AvgRating = float64(ratings) / float64(s.Rated)
	}
	if s.Timed > 0 {
		s.AvgDays = days / float64(s.Timed)
	}
	for _, k := range books.Statuses {
		s.Status = append(s.Status, Bar{k, status[k]})
	}
	s.Years, s.Months = bars(years), bars(months)
	for _, list := range [][]Bar{s.Status, s.Years, s.Months} {
		for _, b := range list {
			s.Max = max(s.Max, b.Count)
		}
	}
	return s
}

// bars lists the newest period first.
func bars(m map[string]int) []Bar {
	var out []Bar
	for k, v := range m {
		out = append(out, Bar{k, v})
	}
	slices.SortFunc(out, func(a, b Bar) int {
		if a.Label > b.Label {
			return -1
		}
		return 1
	})
	return out
}
