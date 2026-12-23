package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/bitofbytes-io/dined/internal/places"
)

func TestRenderHomeActions(t *testing.T) {
	for _, tc := range []struct {
		name          string
		authenticated bool
		want, other   string
	}{
		{"logged out", false, `href="/api/auth/google" hx-boost="false">Log In`, `href="/log"`},
		{"logged in", true, `href="/log">Log a Dine</a>`, `>Log In</a>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rendered := renderPage(t, "home", HomeData{LayoutData: LayoutData{Authenticated: tc.authenticated}, Turn: &model.Person{Name: "Aiden"}})
			requireFragments(t, rendered, tc.want, `href="/where-to-eat?spin=1"`, "Aiden’s turn to pick!", `/static/assets/menu/counter.webp`)
			if strings.Contains(rendered, tc.other) || strings.Contains(rendered, `action="/dines"`) != tc.authenticated {
				t.Fatalf("wrong navigation for %s", tc.name)
			}
		})
	}
}

func TestMenuArtwork(t *testing.T) {
	for _, category := range places.Categories() {
		art := dishArt("", category)
		if art == "cloche" && category != "Other" {
			t.Errorf("no artwork for %s", category)
		}
	}
	for _, set := range []map[string]string{categoryArt, specialtyArt} {
		for _, art := range set {
			if _, err := os.Stat(filepath.Join("..", "..", "static", "assets", "menu", art+".webp")); err != nil {
				t.Error(err)
			}
		}
	}
	for _, tc := range []struct{ name, category, want string }{
		{"Nori Ramen", "Japanese", "ramen"}, {"Louie's Pizza", "Italian", "pizza"}, {"", "Mexican", "tacos"}, {"Cafeine", "Unknown", "cloche"}, {"", "../../", "cloche"},
	} {
		if got := dishArt(tc.name, tc.category); got != tc.want {
			t.Errorf("art for %q/%q = %q, want %q", tc.name, tc.category, got, tc.want)
		}
	}
}
