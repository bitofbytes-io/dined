package server

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/repository"
	"github.com/bitofbytes-io/dined/internal/testutil"
	"github.com/google/uuid"
)

func pickForm(people []model.Person, name, picker string) url.Values {
	form := url.Values{}
	form.Set("restaurant_name", name)
	form.Set("visited_at", "2026-09-27T18:00")
	if picker != "" {
		form.Set("picker_id", picker)
	}
	form.Set("price_level", "2")
	form.Set("rating_"+people[0].ID.String(), "8")
	form.Set("rating_"+people[1].ID.String(), "9")
	return form
}

func TestRouterLogPageDefaultsPickerToEverybody(t *testing.T) {
	store := repository.NewMemoryStore()
	people := storePeople(t, store)
	router, token := newAuthenticatedTestRouter(t, store)
	rec := getWithSession(router, token, "/log")
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("log status: %d", rec.Code)
	}
	form := testutil.Form(t, body, "/visits")
	testutil.CheckFields(t, form, map[string]string{"picker_id": "everybody"})
	labels := map[string]string{"everybody": "Everybody"}
	for _, p := range people {
		labels[p.ID.String()] = p.Name
	}
	for input := range form.Descendants() {
		if testutil.Attr(input, "name") != "picker_id" {
			continue
		}
		id := testutil.Attr(input, "value")
		want, ok := labels[id]
		if !ok || testutil.Attr(input, "type") != "radio" || input.Parent.Data != "label" || testutil.Text(input.Parent) != want {
			t.Errorf("unexpected picker %s with label %q", id, testutil.Text(input.Parent))
		}
		delete(labels, id)
	}
	if len(labels) != 0 {
		t.Errorf("missing pickers %v", labels)
	}
}

func TestRouterCreateVisitAcceptsEverybodyAndBackToBackPicks(t *testing.T) {
	ctx := context.Background()
	store := repository.NewMemoryStore()
	people := storePeople(t, store)
	router, token := newAuthenticatedTestRouter(t, store)

	for _, test := range []struct{ name, picker string }{
		{"Everybody Diner", "everybody"},
		{"No Picker Diner", ""},
		{"Daniel Once", people[0].ID.String()},
		{"Daniel Twice", people[0].ID.String()},
	} {
		rec := postForm(router, token, "/visits", pickForm(people, test.name, test.picker))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("%s: status %d, want %d:\n%s", test.name, rec.Code, http.StatusSeeOther, rec.Body.String())
		}
	}

	visits, err := store.Visits(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	pickers := map[string]string{}
	for _, visit := range visits {
		pickers[visit.Restaurant.Name] = "Everybody"
		if visit.Picker != nil {
			pickers[visit.Restaurant.Name] = visit.Picker.Name
		}
	}
	for name, want := range map[string]string{
		"Everybody Diner": "Everybody",
		"No Picker Diner": "Everybody",
		"Daniel Once":     "Daniel",
		"Daniel Twice":    "Daniel",
	} {
		if pickers[name] != want {
			t.Fatalf("%s picker = %q, want %q", name, pickers[name], want)
		}
	}

	page := getPublic(router, "/dines").Body.String()
	if got := strings.Count(page, "Picked by Everybody"); got != 2 {
		t.Fatalf("/dines shows %d Everybody picks, want 2:\n%s", got, page)
	}
	// The seeded demo dine is also Daniel's.
	if got := strings.Count(page, "Picked by Daniel"); got != 3 {
		t.Fatalf("/dines shows %d Daniel picks, want 3:\n%s", got, page)
	}
}

func TestRouterRejectsInvalidPickerWithBadRequest(t *testing.T) {
	ctx := context.Background()
	store := repository.NewMemoryStore()
	people := storePeople(t, store)
	router, token := newAuthenticatedTestRouter(t, store)
	before, err := store.Visits(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}

	for _, picker := range []string{"nobody", "Everybody", uuid.NewString()} {
		rec := postForm(router, token, "/visits", pickForm(people, "Bad Picker Diner", picker))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Picked by must be Everybody or one of the family.") {
			t.Fatalf("create picker=%q: status %d, want 400 with a friendly message: %s", picker, rec.Code, rec.Body.String())
		}

		edit := pickForm(people, "", picker)
		edit.Set("restaurant_id", before[0].Restaurant.ID.String())
		rec = postForm(router, token, "/visits/"+before[0].ID.String(), edit)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Picked by must be Everybody or one of the family.") {
			t.Fatalf("update picker=%q: status %d, want 400 with a friendly message: %s", picker, rec.Code, rec.Body.String())
		}
	}

	after, err := store.Visits(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("invalid pickers created visits: %d, want %d", len(after), len(before))
	}
	if restaurants, err := store.Restaurants(ctx, "Bad Picker Diner"); err != nil || len(restaurants) != 0 {
		t.Fatalf("invalid pickers created restaurants: %#v, err = %v", restaurants, err)
	}
	unchanged, err := store.Visit(ctx, before[0].ID)
	if err != nil || unchanged.Picker == nil || unchanged.Picker.ID != before[0].Picker.ID {
		t.Fatalf("invalid picker changed the visit: %#v, err = %v", unchanged, err)
	}
}

func TestRouterEditVisitChangesPicker(t *testing.T) {
	ctx := context.Background()
	store := repository.NewMemoryStore()
	people := storePeople(t, store)
	router, token := newAuthenticatedTestRouter(t, store)
	visits, err := store.Visits(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	visit := visits[0]

	hasClass := func(classes, want string) bool {
		tokens := strings.FieldsFunc(classes, func(r rune) bool {
			return strings.ContainsRune(" \t\n\f\r", r)
		})
		return slices.Contains(tokens, want)
	}
	checkPicker := func(value, name string) {
		t.Helper()
		action := "/visits/" + visit.ID.String()
		page := getWithSession(router, token, action+"/edit").Body.String()
		form := testutil.Form(t, page, action)
		testutil.CheckFields(t, form, map[string]string{"picker_id": value})
		for n := range form.Descendants() {
			if n.Data == "summary" && hasClass(testutil.Attr(n.Parent, "class"), "picker-menu") {
				if got := testutil.Text(n); got != name {
					t.Errorf("picker summary = %q, want %q", got, name)
				}
				return
			}
		}
		t.Fatal("missing picker summary")
	}
	checkPicker(visit.Picker.ID.String(), visit.Picker.Name)

	for _, picker := range []struct{ value, name string }{
		{"everybody", "Everybody"},
		{people[3].ID.String(), people[3].Name},
	} {
		form := pickForm(people, "", picker.value)
		form.Set("restaurant_id", visit.Restaurant.ID.String())
		if rec := postForm(router, token, "/visits/"+visit.ID.String(), form); rec.Code != http.StatusSeeOther {
			t.Fatalf("edit picker=%s: status %d:\n%s", picker.value, rec.Code, rec.Body.String())
		}
		checkPicker(picker.value, picker.name)
	}
}
