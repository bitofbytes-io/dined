package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/bitofbytes-io/dined/internal/model"
)

// SpinChoices includes each open restaurant once, even when no ratings
// qualify for its average. The latest visit counts regardless of rating.
func (s *Store) SpinChoices(ctx context.Context) ([]model.SpinChoice, error) {
	rows, err := s.pool.Query(ctx, `WITH`+aggregateRatingsCTE+`,
		history AS (
			SELECT v.restaurant_id, MAX(v.visited_at) AS last_visit,
			       AVG(vr.rating) AS average_rating
			FROM dining_visits v
			LEFT JOIN aggregate_ratings vr ON vr.visit_id = v.id
			GROUP BY v.restaurant_id
		)
		SELECT `+restaurantColumns+`, h.last_visit, COALESCE(h.average_rating, 0), h.average_rating IS NOT NULL
		FROM restaurants r
		JOIN history h ON h.restaurant_id = r.id
		WHERE r.closed_at IS NULL
		ORDER BY r.name, r.id`, model.MinAggregateRaters)
	if err != nil {
		return nil, fmt.Errorf("spinner choices: %w", err)
	}
	defer rows.Close()

	var choices []model.SpinChoice
	for rows.Next() {
		var choice model.SpinChoice
		dest := append(restaurantDest(&choice.Restaurant), &choice.LastVisitedAt, &choice.AverageRating, &choice.HasAverage)
		if err := rows.Scan(dest...); err != nil {
			return nil, fmt.Errorf("scan spinner choice: %w", err)
		}
		choices = append(choices, choice)
	}
	return choices, rows.Err()
}

// PickCounts counts each person's picks since a time, in people order, with
// their latest pick ever. Everybody picks count for no one.
func (s *Store) PickCounts(ctx context.Context, since time.Time) ([]model.PickCount, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT p.id, p.name, p.avatar_color,
		       COUNT(v.id) FILTER (WHERE v.visited_at >= $1),
		       MAX(v.visited_at)
		FROM persons p
		LEFT JOIN dining_visits v ON v.picked_by_person_id = p.id
		GROUP BY p.id, p.name, p.avatar_color, p.sort_order
		ORDER BY p.sort_order`, since)
	if err != nil {
		return nil, fmt.Errorf("pick counts: %w", err)
	}
	defer rows.Close()

	var counts []model.PickCount
	for rows.Next() {
		var count model.PickCount
		if err := rows.Scan(&count.Person.ID, &count.Person.Name, &count.Person.AvatarColor, &count.Picks, &count.LastPickedAt); err != nil {
			return nil, fmt.Errorf("scan pick count: %w", err)
		}
		counts = append(counts, count)
	}
	return counts, rows.Err()
}
