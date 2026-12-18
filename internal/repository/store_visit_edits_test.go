package repository

import (
	"context"
	"testing"
	"time"
)

func TestPostgresDeleteVisitCascades(t *testing.T) {
	store := postgresStore(t)
	visitID, _ := createPostgresVisit(t, store)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := store.DeleteVisit(ctx, visitID); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"visit_participant_ratings", "visit_tags", "visit_photos"} {
		if count := countPostgresRows(t, store, "SELECT COUNT(*) FROM "+table+" WHERE visit_id = $1", visitID); count != 0 {
			t.Fatalf("%s rows after delete = %d, want 0", table, count)
		}
	}
}
