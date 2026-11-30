package values

import (
	"errors"
	"reflect"
	"testing"
)

func TestParsePath(t *testing.T) {
	tests := []struct {
		in      string
		want    Path
		wantErr bool
	}{
		{in: "global", want: Path{"global"}},
		{in: "global.cattle.clusterId", want: Path{"global", "cattle", "clusterId"}},
		{in: `labels.app\.kubernetes\.io/name`, want: Path{"labels", "app.kubernetes.io/name"}},
		{in: `a\\.b`, want: Path{`a\`, "b"}},
		{in: "", wantErr: true},
		{in: "a..b", wantErr: true},
		{in: ".a", wantErr: true},
		{in: "a.", wantErr: true},
		{in: `a\x`, wantErr: true},
		{in: `a\`, wantErr: true},
	}
	for _, tt := range tests {
		got, err := ParsePath(tt.in)
		if (err != nil) != tt.wantErr {
			t.Fatalf("ParsePath(%q) err = %v, wantErr %v", tt.in, err, tt.wantErr)
		}
		if !tt.wantErr && !reflect.DeepEqual(got, tt.want) {
			t.Errorf("ParsePath(%q) = %#v, want %#v", tt.in, got, tt.want)
		}
	}
}

func TestPathStringRoundTrip(t *testing.T) {
	for _, s := range []string{"a", "a.b.c", `x\.y.z`, `a\\.b`} {
		p := MustParsePath(s)
		if got := p.String(); got != s {
			t.Errorf("round trip %q -> %q", s, got)
		}
	}
}

func TestGetHas(t *testing.T) {
	tree := map[string]any{
		"global": map[string]any{
			"cattle": map[string]any{"clusterId": "c-1", "nullish": nil},
			"list":   []any{"a"},
		},
	}
	if v, ok := Get(tree, MustParsePath("global.cattle.clusterId")); !ok || v != "c-1" {
		t.Errorf("Get clusterId = %v, %v", v, ok)
	}
	if !Has(tree, MustParsePath("global.cattle.nullish")) {
		t.Error("a key holding nil must count as present")
	}
	if Has(tree, MustParsePath("global.cattle.missing")) {
		t.Error("missing key reported present")
	}
	if Has(tree, MustParsePath("global.list.x")) {
		t.Error("path through a list must not be present")
	}
}

func TestSet(t *testing.T) {
	tree := map[string]any{}
	if err := Set(tree, MustParsePath("global.cattle.url"), "https://r"); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"global": map[string]any{"cattle": map[string]any{"url": "https://r"}}}
	if !reflect.DeepEqual(tree, want) {
		t.Fatalf("got %#v", tree)
	}

	// nil intermediate is replaced by a map
	tree = map[string]any{"global": nil}
	if err := Set(tree, MustParsePath("global.cattle.url"), "x"); err != nil {
		t.Fatal(err)
	}
	if v, _ := Get(tree, MustParsePath("global.cattle.url")); v != "x" {
		t.Errorf("got %v", v)
	}

	// scalar intermediate is never overwritten, and nothing is half-created
	tree = map[string]any{"global": map[string]any{"cattle": "oops"}}
	err := Set(tree, MustParsePath("global.cattle.windows.enabled"), true)
	if !errors.Is(err, ErrNotAMap) {
		t.Fatalf("err = %v, want ErrNotAMap", err)
	}
	if !reflect.DeepEqual(tree, map[string]any{"global": map[string]any{"cattle": "oops"}}) {
		t.Errorf("tree modified on failure: %#v", tree)
	}

	// stored value is a copy
	src := map[string]any{"a": "b"}
	tree = map[string]any{}
	_ = Set(tree, Path{"x"}, src)
	src["a"] = "changed"
	if v, _ := Get(tree, MustParsePath("x.a")); v != "b" {
		t.Error("Set must store a deep copy")
	}
}

func TestDelete(t *testing.T) {
	tree := map[string]any{
		"global": map[string]any{"cattle": map[string]any{"url": "u"}},
		"keep":   true,
	}
	if !Delete(tree, MustParsePath("global.cattle.url")) {
		t.Fatal("expected delete")
	}
	if !reflect.DeepEqual(tree, map[string]any{"keep": true}) {
		t.Errorf("empty parents not pruned: %#v", tree)
	}

	tree = map[string]any{"global": map[string]any{"cattle": map[string]any{"url": "u", "clusterId": "c"}}}
	Delete(tree, MustParsePath("global.cattle.url"))
	if !Has(tree, MustParsePath("global.cattle.clusterId")) {
		t.Error("sibling removed")
	}
	if Delete(tree, MustParsePath("global.nope.x")) {
		t.Error("deleting a missing key must report false")
	}
}

func TestDeepCopyIndependent(t *testing.T) {
	orig := map[string]any{"a": map[string]any{"b": []any{map[string]any{"c": 1}}}}
	cp := CopyMap(orig)
	cp["a"].(map[string]any)["b"].([]any)[0].(map[string]any)["c"] = 2
	if orig["a"].(map[string]any)["b"].([]any)[0].(map[string]any)["c"] != 1 {
		t.Error("copy shares state with original")
	}
	if CopyMap(nil) == nil {
		t.Error("CopyMap(nil) must return a non-nil map")
	}
}

func TestHashEqual(t *testing.T) {
	a := map[string]any{"x": 1, "y": []any{"a", true}}
	b := map[string]any{"y": []any{"a", true}, "x": float64(1)}
	if !Equal(a, b) {
		t.Error("structurally equal values must be Equal")
	}
	if Equal("1", 1) {
		t.Error("string and number must differ")
	}
	if Equal(nil, "") {
		t.Error("nil and empty string must differ")
	}
}
