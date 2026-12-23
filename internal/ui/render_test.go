package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAssetAppendsStaticFileVersion(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "styles.css"), []byte("body{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	modTime := time.Unix(1715451234, 0)
	if err := os.Chtimes(filepath.Join(dir, "styles.css"), modTime, modTime); err != nil {
		t.Fatal(err)
	}
	loadTestAssetVersions(t, dir)

	got := string(asset("/static/styles.css"))
	want := "/static/styles.css?v=1715451234"
	if got != want {
		t.Fatalf("asset() = %q, want %q", got, want)
	}
}

func TestAssetFallsBackWhenFileMissing(t *testing.T) {
	loadTestAssetVersions(t, t.TempDir())

	got := string(asset("/static/missing.css"))
	want := "/static/missing.css"
	if got != want {
		t.Fatalf("asset() = %q, want %q", got, want)
	}
}

func TestAssetDoesNotVersionPathsOutsideStatic(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "static")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example"), 0o644); err != nil {
		t.Fatal(err)
	}
	loadTestAssetVersions(t, dir)

	got := string(asset("/static/../go.mod"))
	if got != "/static/../go.mod" {
		t.Fatalf("asset() = %q, want original path", got)
	}
}

func TestRenderUsesVersionedStylesheetAndScript(t *testing.T) {
	dir := t.TempDir()
	files := []string{"styles.css", "htmx.min.js"}
	for _, file := range files {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(file), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	loadTestAssetVersions(t, dir)

	rendered := renderPage(t, "login", LoginData{})
	requireFragments(t, rendered, `href="/static/styles.css?v=`, `src="/static/htmx.min.js?v=`)
}

func TestRenderLoginOAuthLinkOptsOutOfBoost(t *testing.T) {
	rendered := renderPage(t, "login", LoginData{})
	requireFragments(t, rendered, `href="/api/auth/google" hx-boost="false"`)
}

func TestStaticScriptsAreSplitByFeature(t *testing.T) {
	const maxLines = 300
	scripts := staticScripts(t)
	entry := scripts["app.js"]
	for path, script := range scripts {
		if strings.Contains(script, "{{") {
			t.Errorf("static/%s contains template actions", path)
		}
		if lines := strings.Count(script, "\n"); lines > maxLines {
			t.Errorf("static/%s has %d lines, want at most %d", path, lines, maxLines)
		}
		if path != "app.js" && !strings.Contains(entry, `import "./`+path+`";`) {
			t.Errorf("static/app.js does not import static/%s", path)
		}
	}
}
