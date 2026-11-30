package values

import (
	"reflect"
	"testing"
)

// Paths come from records stored on releases, so parsing must never panic and must round trip.
func FuzzParsePath(f *testing.F) {
	for _, s := range []string{"global.cattle.url", `a\.b.c`, `a\\.b`, "", ".", "a..b", `a\`, `\x`, "ü.ñ"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		p, err := ParsePath(s)
		if err != nil {
			return
		}
		if len(p) == 0 {
			t.Fatalf("ParsePath(%q) returned an empty path without error", s)
		}
		again, err := ParsePath(p.String())
		if err != nil || !reflect.DeepEqual(again, p) {
			t.Fatalf("round trip %q -> %q -> %#v, %v", s, p.String(), again, err)
		}

		// Set then Get on the parsed path must agree, and Delete must leave the tree empty.
		tree := map[string]any{}
		if err := Set(tree, p, "v"); err != nil {
			t.Fatalf("Set(%#v): %v", p, err)
		}
		if v, ok := Get(tree, p); !ok || v != "v" {
			t.Fatalf("Get after Set(%#v) = %v, %v", p, v, ok)
		}
		if !Delete(tree, p) || len(tree) != 0 {
			t.Fatalf("Delete(%#v) left %v", p, tree)
		}
	})
}
