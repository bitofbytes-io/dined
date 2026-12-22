package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func postgresVisitInput(t *testing.T, store *Store, name string) model.VisitInput {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	people, err := store.People(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return model.VisitInput{
		RestaurantName: name,
		VisitedAt:      time.Now().Add(-time.Hour),
		PickerID:       &people[0].ID,
		PriceLevel:     2,
		Ratings:        map[uuid.UUID]float64{people[0].ID: 8},
	}
}

func countPostgresRows(t *testing.T, store *Store, query string, args ...any) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var count int
	if err := store.pool.QueryRow(ctx, query, args...).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

// backendPID returns the server backend PID of conn.
func backendPID(ctx context.Context, t *testing.T, conn *pgx.Conn) int32 {
	t.Helper()
	var pid int32
	if err := conn.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	return pid
}

// waitForBlockedBy polls until some backend is waiting on a lock held by blockerPID,
// so an unrelated session on a shared test database cannot satisfy the wait.
func waitForBlockedBy(ctx context.Context, t *testing.T, observer *pgx.Conn, blockerPID int32, failure string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var waiting int
		if err := observer.QueryRow(ctx, `
			SELECT COUNT(*) FROM pg_stat_activity
			WHERE wait_event_type = 'Lock' AND $1 = ANY(pg_blocking_pids(pid))`, blockerPID).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal(failure)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A concurrent insert of the same place ID must resolve through ON CONFLICT instead of failing.
func TestPostgresCreateVisitUpsertsConcurrentPlaceIDInsert(t *testing.T) {
	store := postgresStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	racer, err := pgx.ConnectConfig(ctx, store.pool.Config().ConnConfig.Copy())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = racer.Close(context.Background()) }()
	tx, err := racer.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	racerPID := backendPID(ctx, t, racer)
	var racerID uuid.UUID
	if err := tx.QueryRow(ctx, `
		INSERT INTO restaurants (name, google_place_id)
		VALUES ('Racing Diner', 'place-race')
		RETURNING id`).Scan(&racerID); err != nil {
		t.Fatal(err)
	}

	input := postgresVisitInput(t, store, "Racing Diner From Google")
	input.GooglePlaceID = "place-race"
	input.Address = "1 Main Street"
	type result struct {
		id  *uuid.UUID
		err error
	}
	done := make(chan result, 1)
	go func() {
		id, err := store.CreateVisit(ctx, input)
		done <- result{id, err}
	}()

	// The place ID lookup cannot see the uncommitted row, so CreateVisit reaches the
	// INSERT and waits on the unique index until the racing transaction commits.
	observer, err := pgx.ConnectConfig(ctx, store.pool.Config().ConnConfig.Copy())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = observer.Close(context.Background()) }()
	waitForBlockedBy(ctx, t, observer, racerPID, "CreateVisit never blocked on the conflicting restaurant insert")
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	got := <-done
	if got.err != nil {
		t.Fatal(got.err)
	}
	restaurant := visitByID(t, store, *got.id).Restaurant
	if restaurant.ID != racerID {
		t.Fatalf("visit restaurant = %s, want concurrently inserted %s", restaurant.ID, racerID)
	}
	if restaurant.Name != "Racing Diner" || restaurant.Address == nil || *restaurant.Address != "1 Main Street" {
		t.Fatalf("upsert should keep the name and fill missing values: %#v", restaurant)
	}
	if count := countPostgresRows(t, store, "SELECT COUNT(*) FROM restaurants WHERE google_place_id = 'place-race'"); count != 1 {
		t.Fatalf("restaurants with place ID = %d, want 1", count)
	}
}

// A visit linking a restaurant to one place must not interleave with another
// linking it to a different place: the second sees the first's place ID and is
// rejected, rather than keeping that ID and filling its own place's metadata.
func TestPostgresChosenRestaurantPlaceCheckWaitsForConcurrentLink(t *testing.T) {
	store := postgresStore(t)
	input := postgresVisitInput(t, store, "Contested Diner")
	first := createTestVisit(t, store, input)
	input.RestaurantID = &first.Restaurant.ID
	input.GooglePlaceID = "place-second"
	input.GoogleMetadata = googleOwnedMetadata()

	_, err := createVisitDuringPlaceLink(t, store, first.Restaurant.ID, "place-first", input)
	var conflict *model.PlaceConflictError
	if !errors.As(err, &conflict) || conflict.Owner != "" {
		t.Fatalf("CreateVisit error = %v, want PlaceConflictError for the now-linked restaurant", err)
	}
	after := visitByID(t, store, first.ID).Restaurant
	if after.GooglePlaceID == nil || *after.GooglePlaceID != "place-first" || after.Phone != nil || after.Latitude != nil {
		t.Fatalf("restaurant should keep the first place and gain no other metadata: %#v", after)
	}
}

// With no RestaurantID, the name and address match must be rechecked after
// the first link commits, so the second place gets its own restaurant.
func TestPostgresCreateVisitRechecksNameAndAddressAfterConcurrentLink(t *testing.T) {
	store := postgresStore(t)
	input := postgresVisitInput(t, store, "Contested Diner")
	input.Address = "5 Elm Street"
	original := createTestVisit(t, store, input)
	input.GooglePlaceID = "place-second"
	input.GoogleMetadata.Phone = "919-555-0199"

	visitID, err := createVisitDuringPlaceLink(t, store, original.Restaurant.ID, "place-first", input)
	if err != nil {
		t.Fatal(err)
	}
	first := visitByID(t, store, original.ID).Restaurant
	if first.ID != original.Restaurant.ID || model.ValueOrEmpty(first.GooglePlaceID) != "place-first" || first.Phone != nil {
		t.Errorf("first visit got restaurant %s, place %q, phone %q, want %s with place-first and no phone",
			first.ID, model.ValueOrEmpty(first.GooglePlaceID), model.ValueOrEmpty(first.Phone), original.Restaurant.ID)
	}
	second := visitByID(t, store, *visitID).Restaurant
	if second.ID == first.ID || model.ValueOrEmpty(second.GooglePlaceID) != input.GooglePlaceID || model.ValueOrEmpty(second.Phone) != input.GoogleMetadata.Phone {
		t.Errorf("second visit got restaurant %s, place %q, phone %q, want a separate restaurant with %q and %q",
			second.ID, model.ValueOrEmpty(second.GooglePlaceID), model.ValueOrEmpty(second.Phone), input.GooglePlaceID, input.GoogleMetadata.Phone)
	}
}

// createVisitDuringPlaceLink commits the link only once CreateVisit is
// blocked on the uncommitted change to the restaurant.
func createVisitDuringPlaceLink(t *testing.T, store *Store, restaurantID uuid.UUID, placeID string, input model.VisitInput) (*uuid.UUID, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	racer, err := pgx.ConnectConfig(ctx, store.pool.Config().ConnConfig.Copy())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = racer.Close(context.Background()) }()
	tx, err := racer.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	racerPID := backendPID(ctx, t, racer)
	if _, err := tx.Exec(ctx, `UPDATE restaurants SET google_place_id = $2 WHERE id = $1`, restaurantID, placeID); err != nil {
		t.Fatal(err)
	}

	type result struct {
		id  *uuid.UUID
		err error
	}
	done := make(chan result, 1)
	go func() {
		id, err := store.CreateVisit(ctx, input)
		done <- result{id, err}
	}()

	observer, err := pgx.ConnectConfig(ctx, store.pool.Config().ConnConfig.Copy())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = observer.Close(context.Background()) }()
	waitForBlockedBy(ctx, t, observer, racerPID, "CreateVisit never waited on the restaurant being linked")
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	got := <-done
	return got.id, got.err
}

func TestTwoRestaurantsClaimTheSamePlace(t *testing.T) {
	for _, match := range []string{"chosen", "name and address"} {
		t.Run(match, func(t *testing.T) {
			store := postgresStore(t)
			a := createTestVisit(t, store, postgresVisitInput(t, store, "A"))
			in := postgresVisitInput(t, store, "B")
			in.Address = "21 Main"
			b := createTestVisit(t, store, in)
			if match == "chosen" {
				in.RestaurantID = &b.Restaurant.ID
			}
			in.GooglePlaceID = "new-shared-place"
			in.GoogleMetadata = googleOwnedMetadata()

			_, err := createVisitDuringPlaceLink(t, store, a.Restaurant.ID, in.GooglePlaceID, in)
			var conflict *model.PlaceConflictError
			if !errors.As(err, &conflict) || conflict.Owner != "A" || conflict.Restaurant != "B" {
				t.Fatalf("expected a conflict naming A and B, got %v", err)
			}
			if got := storeVisitCount(t, store); got != 2 {
				t.Fatalf("visit count = %d, want 2", got)
			}
			if r := storeRestaurantByID(t, store, b.Restaurant.ID); r.GooglePlaceID != nil || r.GoogleRating != nil {
				t.Fatalf("B acquired a link or place metadata after a failed save")
			}
		})
	}
}
