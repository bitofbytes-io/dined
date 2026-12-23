package ui

import (
	"strings"
	"testing"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/google/uuid"
)

func TestRenderYearShowsReview(t *testing.T) {
	tacoID, phoID := uuid.New(), uuid.New()
	data := YearData{
		YearPrev: 2024,
		YearNext: 2026,
		YearReview: &model.YearInReview{
			Year:              2025,
			TotalVisits:       6,
			MonthlyVisits:     [12]int{1, 0, 3, 0, 0, 0, 0, 0, 1, 0, 0, 1},
			NewRestaurants:    4,
			RepeatRestaurants: 1,
			MostVisited:       &model.YearRestaurantStat{ID: tacoID, Name: "Taco Town", VisitCount: 2},
			HighestRated:      &model.YearRestaurantStat{ID: phoID, Name: "Pho Place", AverageRating: 9.5},
			TopPicks:          []model.PersonTopPick{{Person: "Jen", RestaurantID: tacoID, Restaurant: "Taco Town", AverageRating: 8.5}},
		},
	}
	rendered := renderPage(t, "year", data)
	requireFragments(t, rendered,
		"2025 in Review",
		"Dines By Month",
		"New Places",
		"Repeat Places",
		"Taco Town",
		"2 visits",
		`href="/restaurants/`+tacoID.String()+`"`,
		"Pho Place",
		"9.5 avg",
		"Top Pick By Person",
		"Jen",
		"8.5 avg",
		`href="/year/2024"`,
		`href="/year/2026"`,
		`href="/trophy-case"`,
		"--bar-height: 100%;",
		"--bar-height: 33%;",
		"--bar-height: 0%;",
	)
	if got := strings.Count(rendered, `class="year-month-bar"`); got != 12 {
		t.Fatalf("rendered %d month bars, want 12", got)
	}
}

func TestRenderYearWithoutRepeatsOrRatings(t *testing.T) {
	data := YearData{YearReview: &model.YearInReview{Year: 2025, TotalVisits: 1, MonthlyVisits: [12]int{0, 1}, NewRestaurants: 1}}
	rendered := renderPage(t, "year", data)
	requireFragments(t, rendered, "No repeats yet", "Waiting on ratings", "Waiting on rated picks")
	if strings.Contains(rendered, `href="/year/`) {
		t.Fatalf("rendered year links to neighboring years without any:\n%s", rendered)
	}
}

func TestMonthBarsScaleToBusiestMonth(t *testing.T) {
	bars := monthBars([12]int{0, 1, 40, 20})
	if len(bars) != 12 || bars[0].Label != "Jan" || bars[11].Label != "Dec" {
		t.Fatalf("bars = %#v, want January to December", bars)
	}
	// A month with a visit never vanishes beside a much busier one.
	for i, want := range []string{"0%", "6%", "100%", "50%"} {
		if bars[i].Height != want {
			t.Fatalf("bar %d height = %s, want %s", i, bars[i].Height, want)
		}
	}
	if empty := monthBars([12]int{}); empty[5].Height != "0%" {
		t.Fatalf("empty year bar height = %s, want 0%%", empty[5].Height)
	}
}
