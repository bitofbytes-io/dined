package model

import (
	"cmp"
	"slices"
	"time"
)

// PastFavorites selects older favorites without changing the spinner choices.
// A stable sort preserves the original name and ID ordering on a tie.
func PastFavorites(favorites []RestedFavorite, before time.Time) []RestedFavorite {
	var past []RestedFavorite
	for _, f := range favorites {
		if f.LastVisitedAt.Before(before) {
			past = append(past, f)
		}
	}
	slices.SortStableFunc(past, func(a, b RestedFavorite) int {
		return cmp.Or(cmp.Compare(b.AverageRating, a.AverageRating), a.LastVisitedAt.Compare(b.LastVisitedAt))
	})
	return past
}
