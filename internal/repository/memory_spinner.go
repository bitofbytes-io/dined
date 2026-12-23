package repository

import (
	"bytes"
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/google/uuid"
)

func (m *MemoryStore) SpinChoices(context.Context) ([]model.SpinChoice, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	scores := map[uuid.UUID][]float64{}
	lastVisits := map[uuid.UUID]time.Time{}
	for _, visit := range m.visits {
		id := visit.Restaurant.ID
		if visit.VisitedAt.After(lastVisits[id]) {
			lastVisits[id] = visit.VisitedAt
		}
		if !visit.CountsInAggregates() {
			continue
		}
		for _, rating := range visit.Ratings {
			scores[id] = append(scores[id], rating.Score)
		}
	}
	var choices []model.SpinChoice
	for _, restaurant := range m.restaurants {
		last, visited := lastVisits[restaurant.ID]
		if !visited || restaurant.IsClosed() {
			continue
		}
		ratings := scores[restaurant.ID]
		choices = append(choices, model.SpinChoice{
			Restaurant: restaurant, LastVisitedAt: last,
			AverageRating: average(ratings), HasAverage: len(ratings) > 0,
		})
	}
	slices.SortFunc(choices, func(a, b model.SpinChoice) int {
		return cmp.Or(cmp.Compare(a.Restaurant.Name, b.Restaurant.Name), bytes.Compare(a.Restaurant.ID[:], b.Restaurant.ID[:]))
	})
	return choices, nil
}

// PickCounts mirrors the Postgres store: each person's picks since a time and
// latest pick ever, in people order.
func (m *MemoryStore) PickCounts(_ context.Context, since time.Time) ([]model.PickCount, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	counts := make([]model.PickCount, len(m.people))
	byPerson := make(map[uuid.UUID]*model.PickCount, len(m.people))
	for i, person := range m.people {
		counts[i].Person = person
		byPerson[person.ID] = &counts[i]
	}
	for _, visit := range m.visits {
		if visit.Picker == nil {
			continue
		}
		count := byPerson[visit.Picker.ID]
		if count == nil {
			continue
		}
		if !visit.VisitedAt.Before(since) {
			count.Picks++
		}
		if count.LastPickedAt == nil || visit.VisitedAt.After(*count.LastPickedAt) {
			visitedAt := visit.VisitedAt
			count.LastPickedAt = &visitedAt
		}
	}
	return counts, nil
}
