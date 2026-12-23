package model

import (
	"cmp"
	"slices"
	"time"
)

// PastFavorites selects older favorites without changing the spinner choices.
// A stable sort preserves the original name and ID ordering on a tie.
func PastFavorites(choices []SpinChoice, minAverage float64, before time.Time) []SpinChoice {
	var past []SpinChoice
	for _, f := range choices {
		if f.HasAverage && f.AverageRating >= minAverage && f.LastVisitedAt.Before(before) {
			past = append(past, f)
		}
	}
	slices.SortStableFunc(past, func(a, b SpinChoice) int {
		return cmp.Or(cmp.Compare(b.AverageRating, a.AverageRating), a.LastVisitedAt.Compare(b.LastVisitedAt))
	})
	return past
}
