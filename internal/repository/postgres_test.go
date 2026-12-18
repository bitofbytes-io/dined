package repository

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/testutil"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Each test gets an isolated schema in an explicitly configured test database.
func postgresStore(t *testing.T) *Store {
	t.Helper()
	return postgresStoreWithTracer(t, nil)
}

func postgresStoreWithTracer(t *testing.T, tracer pgx.QueryTracer) *Store {
	t.Helper()
	config := testutil.PostgresConfig(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	config.MaxConns = 1
	config.ConnConfig.Tracer = tracer
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	migrations, err := filepath.Glob("../../migrations/*.sql")
	if err != nil || len(migrations) == 0 {
		t.Fatalf("find migrations: %v", err)
	}
	for _, migration := range migrations {
		content, err := os.ReadFile(migration)
		if err != nil {
			t.Fatal(err)
		}
		up, _, _ := strings.Cut(string(content), "-- +goose Down")
		if _, err := pool.Exec(ctx, up); err != nil {
			t.Fatalf("apply %s: %v", migration, err)
		}
	}
	return New(pool)
}

func createPostgresVisit(t *testing.T, store *Store) (uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	people, err := store.People(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tags, err := store.Tags(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.CreateVisit(ctx, model.VisitInput{
		RestaurantName: "Single connection diner",
		VisitedAt:      time.Now(), PickerID: &people[0].ID, PriceLevel: 2,
		Ratings: map[uuid.UUID]float64{people[0].ID: 8.5}, TagIDs: []uuid.UUID{tags[0].ID},
		Photos: []model.VisitPhotoInput{{DataURI: testVisitPhotoDataURI}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var restaurantID uuid.UUID
	if err := store.pool.QueryRow(ctx, "SELECT restaurant_id FROM dining_visits WHERE id=$1", id).Scan(&restaurantID); err != nil {
		t.Fatal(err)
	}
	return *id, restaurantID
}

func TestPostgresPing(t *testing.T) {
	store := postgresStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := store.Ping(ctx); err != nil {
		t.Fatalf("ping open pool: %v", err)
	}
	store.pool.Close()
	if err := store.Ping(ctx); err == nil {
		t.Fatal("expected ping on a closed pool to fail")
	}
}
