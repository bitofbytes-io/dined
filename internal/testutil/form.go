package testutil

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// Form finds one response form by action, independent of attribute order.
func Form(t *testing.T, body, action string) *html.Node {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for n := range doc.Descendants() {
		if n.Type == html.ElementNode && n.Data == "form" && Attr(n, "action") == action {
			return n
		}
	}
	t.Fatalf("no form for %q", action)
	return nil
}

func attribute(n *html.Node, name string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val, true
		}
	}
	return "", false
}

func Attr(n *html.Node, name string) string {
	value, _ := attribute(n, name)
	return value
}

func HasAttr(n *html.Node, name string) bool {
	_, ok := attribute(n, name)
	return ok
}

// Lookup controls outside the log form use HTML's form attribute.
func belongsTo(n, form *html.Node) bool {
	if owner, ok := attribute(n, "form"); ok {
		return owner != "" && owner == Attr(form, "id")
	}
	for p := range n.Ancestors() {
		if p.Data == "form" {
			return p == form
		}
	}
	return false
}

func Text(n *html.Node) string {
	var text strings.Builder
	for child := range n.Descendants() {
		if child.Type == html.TextNode {
			text.WriteString(child.Data)
		}
	}
	return strings.TrimSpace(text.String())
}

// CheckFields checks explicit values, including selected options and checked
// inputs. A missing field is distinct from a field submitted empty.
func CheckFields(t *testing.T, form *html.Node, want map[string]string) {
	t.Helper()
	got := map[string]string{}
	doc := form
	for doc.Parent != nil {
		doc = doc.Parent
	}
	for n := range doc.Descendants() {
		name := Attr(n, "name")
		if _, ok := want[name]; !ok || !belongsTo(n, form) {
			continue
		}
		switch n.Data {
		case "textarea":
			got[name] = Text(n)
		case "select":
			for o := range n.Descendants() {
				if o.Data == "option" && HasAttr(o, "selected") {
					got[name] = Attr(o, "value")
					if !HasAttr(o, "value") {
						got[name] = Text(o)
					}
				}
			}
		case "input":
			kind := Attr(n, "type")
			if (kind == "radio" || kind == "checkbox") && !HasAttr(n, "checked") {
				continue
			}
			if _, ok := got[name]; ok {
				t.Errorf("multiple values for %s", name)
			}
			got[name] = Attr(n, "value")
		}
	}
	for key, value := range want {
		if actual, ok := got[key]; !ok || actual != value {
			t.Errorf("field %q (present=%t) = %q, want %q", key, ok, actual, value)
		}
	}
}
