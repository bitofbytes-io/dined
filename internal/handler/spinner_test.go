package handler

import (
	"testing"
	"time"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/google/uuid"
)

func spinTestChoice(name string) model.SpinChoice {
	return model.SpinChoice{Restaurant: model.Restaurant{ID: uuid.New(), Name: name}}
}

func TestPickSpinChoiceSkipsTheLastPick(t *testing.T) {
	choices := []model.SpinChoice{spinTestChoice("First"), spinTestChoice("Second")}
	first := func(int) int { return 0 }
	if got := pickSpinChoice(choices, choices[0].Restaurant.ID, first); got.Restaurant.Name != "Second" {
		t.Fatalf("picked %s again, want Second", got.Restaurant.Name)
	}
	if got := pickSpinChoice(choices, uuid.Nil, first); got.Restaurant.Name != "First" {
		t.Fatalf("picked %s, want First", got.Restaurant.Name)
	}
	// With only one choice, the spin lands on it again.
	if got := pickSpinChoice(choices[:1], choices[0].Restaurant.ID, first); got.Restaurant.Name != "First" {
		t.Fatalf("picked %s, want First", got.Restaurant.Name)
	}
}

func TestSpinReelLeavesOutThePick(t *testing.T) {
	var choices []model.SpinChoice
	for _, name := range []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J"} {
		choices = append(choices, spinTestChoice(name))
	}
	reel := spinReel(choices, choices[0])
	if len(reel) != spinReelSize {
		t.Fatalf("reel = %v, want %d names", reel, spinReelSize)
	}
	for _, name := range reel {
		if name == "A" {
			t.Fatalf("reel = %v, want the pick left out", reel)
		}
	}
	if reel := spinReel(choices[:1], choices[0]); len(reel) != 0 {
		t.Fatalf("reel = %v, want none for a single choice", reel)
	}
}

func TestWhoseTurnHasFewestRecentPicks(t *testing.T) {
	at := func(day int) *time.Time {
		when := time.Date(2026, 9, day, 18, 0, 0, 0, time.UTC)
		return &when
	}
	person := func(name string) model.Person { return model.Person{ID: uuid.New(), Name: name} }
	people := []model.Person{person("Daniel"), person("Jen"), person("Caleb"), person("Aiden")}
	tests := []struct {
		name  string
		picks [4]int
		last  [4]*time.Time
		want  string
	}{
		{"fewest picks", [4]int{3, 1, 2, 4}, [4]*time.Time{at(20), at(10), at(5), at(1)}, "Jen"},
		{"tie goes to the longest wait", [4]int{1, 1, 1, 2}, [4]*time.Time{at(20), at(10), at(15), at(1)}, "Jen"},
		{"never picked waits longest", [4]int{}, [4]*time.Time{at(1), nil, nil, at(2)}, "Jen"},
		{"then people order", [4]int{}, [4]*time.Time{}, "Daniel"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			counts := make([]model.PickCount, len(people))
			for i, p := range people {
				counts[i] = model.PickCount{Person: p, Picks: tt.picks[i], LastPickedAt: tt.last[i]}
			}
			got := whoseTurn(counts)
			if got == nil || got.Name != tt.want {
				t.Fatalf("whose turn = %v, want %s", got, tt.want)
			}
		})
	}
	if got := whoseTurn(nil); got != nil {
		t.Fatalf("whose turn with no people = %v, want nil", got)
	}
}
