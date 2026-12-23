package handler

import (
	"log/slog"
	"math/rand/v2"
	"net/http"
	"time"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/ui"
	"github.com/google/uuid"
)

const (
	// spinTurnDays is how far back whose turn it is counts picks.
	spinTurnDays = 90
	// pastFavoriteMonths is how long since the latest dine puts a favorite on
	// that list.
	pastFavoriteMonths = 6
	// spinReelSize caps the other names the result card flashes through.
	spinReelSize = 8

	pastFavoriteMinAverage = 7.0
)

// Spinner picks from all previously visited restaurants that are still open.
func (h *Handler) Spinner(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := time.Now()
	choices, err := h.store.SpinChoices(ctx)
	if err != nil {
		h.error(w, "spinner choices", err)
		return
	}
	spin := ui.Spin{
		Total:                  len(choices),
		TurnDays:               spinTurnDays,
		PastFavorites:          model.PastFavorites(choices, pastFavoriteMinAverage, now.AddDate(0, -pastFavoriteMonths, 0)),
		PastFavoriteMonths:     pastFavoriteMonths,
		PastFavoriteMinAverage: pastFavoriteMinAverage,
	}
	query := r.URL.Query()
	if query.Get("spin") != "" && len(choices) > 0 {
		last, _ := uuid.Parse(query.Get("last"))
		pick := pickSpinChoice(choices, last, rand.IntN)
		spin.Pick = &pick
		spin.Reel = spinReel(choices, pick)
		counts, err := h.store.PickCounts(ctx, now.AddDate(0, 0, -spinTurnDays))
		if err != nil {
			// The pick still stands without whose turn it is.
			slog.Warn("spinner pick counts", "error", err)
		}
		spin.Turn = whoseTurn(counts)
	}
	h.render(w, "spinner", ui.SpinnerData{LayoutData: h.layout(r, "Where should we eat?"), Spin: &spin})
}

// pickSpinChoice picks one choice with intn, skipping the restaurant the last
// spin landed on when there is anything else to land on.
func pickSpinChoice(choices []model.SpinChoice, last uuid.UUID, intn func(int) int) model.SpinChoice {
	if len(choices) > 1 {
		for i := range choices {
			if choices[i].Restaurant.ID == last {
				index := intn(len(choices) - 1)
				if index >= i {
					index++
				}
				return choices[index]
			}
		}
	}
	return choices[intn(len(choices))]
}

// spinReel lists, in random order, up to spinReelSize names of the other
// choices for the result card to flash through.
func spinReel(choices []model.SpinChoice, pick model.SpinChoice) []string {
	var names []string
	for _, choice := range choices {
		if choice.Restaurant.ID != pick.Restaurant.ID {
			names = append(names, choice.Restaurant.Name)
		}
	}
	rand.Shuffle(len(names), func(i, j int) { names[i], names[j] = names[j], names[i] })
	if len(names) > spinReelSize {
		names = names[:spinReelSize]
	}
	return names
}

// whoseTurn is the person with the fewest recent picks. Ties go to whoever
// picked longest ago, someone who never picked first, and then to people order.
func whoseTurn(counts []model.PickCount) *model.Person {
	var best *model.PickCount
	for i := range counts {
		count := &counts[i]
		if best == nil || count.Picks < best.Picks ||
			(count.Picks == best.Picks && pickedEarlier(count.LastPickedAt, best.LastPickedAt)) {
			best = count
		}
	}
	if best == nil {
		return nil
	}
	return &best.Person
}

// pickedEarlier reports whether a last pick at a comes strictly before one at
// b, where nil means never.
func pickedEarlier(a, b *time.Time) bool {
	if a == nil {
		return b != nil
	}
	return b != nil && a.Before(*b)
}
