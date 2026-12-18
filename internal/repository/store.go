package repository

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	pool *pgxpool.Pool
}

type DinerStore interface {
	// Ping reports whether the backing database is reachable.
	Ping(context.Context) error
	People(context.Context) ([]model.Person, error)
	Tags(context.Context) ([]model.Tag, error)
	Restaurants(context.Context, string) ([]model.Restaurant, error)
	Restaurant(context.Context, uuid.UUID) (*model.Restaurant, error)
	RestaurantsByPlaceIDs(context.Context, []string) (map[string]model.Restaurant, error)
	VisitBelongsToRestaurant(ctx context.Context, visitID, restaurantID uuid.UUID) (bool, error)
	Visit(context.Context, uuid.UUID) (*model.Visit, error)
	Visits(context.Context, int) ([]model.Visit, error)
	VisitsPage(ctx context.Context, filter model.VisitFilter, limit, offset int) ([]model.Visit, error)
	CountVisits(context.Context, model.VisitFilter) (int, error)
	VisitFilterOptions(context.Context) (model.VisitFilterOptions, error)
	VisitPosition(context.Context, uuid.UUID) (int, bool, error)
	VisitPhoto(context.Context, uuid.UUID, string) (*model.VisitPhoto, error)
	RestaurantVisits(context.Context, uuid.UUID) ([]model.Visit, error)
	RestaurantVisitSummaries(context.Context, []uuid.UUID) (map[uuid.UUID][]model.Visit, error)
	VisitedRestaurantMapPoints(context.Context) ([]model.RestaurantMapPoint, error)
	CreateVisit(context.Context, model.VisitInput) (*uuid.UUID, error)
	UpdateVisit(context.Context, uuid.UUID, model.VisitInput) error
	UpdateRestaurantGoogleMetadata(context.Context, uuid.UUID, model.GoogleRestaurantMetadata) error
	// LinkRestaurantGooglePlace sets the restaurant's Google place ID and
	// overwrites its Google-sourced fields with the link's non-empty values.
	// It returns a *model.PlaceConflictError when another restaurant owns the
	// place or this one is linked to a different place, and
	// model.ErrRestaurantNotFound for an unknown restaurant.
	LinkRestaurantGooglePlace(context.Context, uuid.UUID, model.GooglePlaceLink) error
	DeleteVisit(context.Context, uuid.UUID) error
	DeleteRestaurantIfUnvisited(context.Context, uuid.UUID) (bool, error)
	UpdateRestaurant(context.Context, uuid.UUID, model.RestaurantInput) error
	ToggleChain(context.Context, uuid.UUID, bool) error
	Stats(context.Context) (model.Stats, error)
	YearInReview(ctx context.Context, year int) (model.YearInReview, error)
	CountWantToTry(context.Context) (int, error)
	WantToTry(context.Context) ([]model.WantToTryItem, error)
	WantToTryItem(context.Context, uuid.UUID) (*model.WantToTryItem, error)
	SaveWantToTry(context.Context, model.WantToTryInput) (*model.WantToTrySave, error)
	DeleteWantToTry(context.Context, uuid.UUID) error
	RestedFavorites(ctx context.Context, minAverage float64, lastVisitedBefore time.Time) ([]model.RestedFavorite, error)
	PickCounts(ctx context.Context, since time.Time) ([]model.PickCount, error)
}

func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

func (s *Store) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

func (s *Store) People(ctx context.Context) ([]model.Person, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, name, avatar_color FROM persons ORDER BY sort_order`)
	if err != nil {
		return nil, fmt.Errorf("list people: %w", err)
	}
	return collectByPosition[model.Person](rows, "scan person")
}

func (s *Store) Tags(ctx context.Context) ([]model.Tag, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, name FROM tags ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("list tags: %w", err)
	}
	return collectByPosition[model.Tag](rows, "scan tag")
}

// collectByPosition requires the SELECT columns to match T's fields in order.
func collectByPosition[T any](rows pgx.Rows, operation string) ([]T, error) {
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[T])
	if err != nil {
		return nil, fmt.Errorf("%s: %w", operation, err)
	}
	if len(items) == 0 {
		return nil, nil
	}
	return items, nil
}

func nullableString(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return &value
}
