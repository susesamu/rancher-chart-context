// Package values reads and writes Helm values trees (map[string]any, []any, scalars) by dotted
// path, e.g. "global.cattle.clusterId". A literal dot in a key is written as `\.`.
package values

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Path is a parsed path, one map key per element.
type Path []string

// ErrNotAMap means a path goes through a non-map value, which Set won't overwrite.
var ErrNotAMap = errors.New("intermediate value is not a map")

// ParsePath parses a dotted path. `\.` is a literal dot and `\\` a literal backslash.
func ParsePath(s string) (Path, error) {
	if s == "" {
		return nil, errors.New("empty path")
	}
	var (
		out []string
		cur strings.Builder
	)
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '\\':
			if i+1 >= len(s) || (s[i+1] != '.' && s[i+1] != '\\') {
				return nil, fmt.Errorf("path %q: invalid escape at offset %d", s, i)
			}
			cur.WriteByte(s[i+1])
			i++
		case '.':
			if cur.Len() == 0 {
				return nil, fmt.Errorf("path %q: empty segment", s)
			}
			out = append(out, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	if cur.Len() == 0 {
		return nil, fmt.Errorf("path %q: empty segment", s)
	}
	return append(out, cur.String()), nil
}

// MustParsePath is ParsePath for constant paths; it panics on error.
func MustParsePath(s string) Path {
	p, err := ParsePath(s)
	if err != nil {
		panic(err)
	}
	return p
}

// String returns the escaped dotted form.
func (p Path) String() string {
	parts := make([]string, len(p))
	for i, seg := range p {
		parts[i] = strings.ReplaceAll(strings.ReplaceAll(seg, `\`, `\\`), ".", `\.`)
	}
	return strings.Join(parts, ".")
}

// Get returns the value at path and whether the key is present (a nil value is present).
func Get(tree map[string]any, p Path) (any, bool) {
	var cur any = tree
	for _, seg := range p {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = m[seg]; !ok {
			return nil, false
		}
	}
	return cur, true
}

func Has(tree map[string]any, p Path) bool {
	_, ok := Get(tree, p)
	return ok
}

// Set stores a copy of v at path, creating missing or nil parents. A non-map parent returns
// ErrNotAMap and leaves the tree unchanged: it can only be met before anything is created.
func Set(tree map[string]any, p Path, v any) error {
	if len(p) == 0 {
		return errors.New("empty path")
	}
	m := tree
	for _, seg := range p[:len(p)-1] {
		switch next := m[seg].(type) {
		case map[string]any:
			m = next
		case nil:
			n := map[string]any{}
			m[seg], m = n, n
		default:
			return fmt.Errorf("set %s: %q: %w", p, seg, ErrNotAMap)
		}
	}
	m[p[len(p)-1]] = DeepCopy(v)
	return nil
}

// Delete removes the key at path and prunes parents left empty. It reports whether a key was removed.
func Delete(tree map[string]any, p Path) bool {
	if len(p) == 0 {
		return false
	}
	parents := make([]map[string]any, 0, len(p))
	cur := tree
	for _, seg := range p[:len(p)-1] {
		parents = append(parents, cur)
		next, ok := cur[seg].(map[string]any)
		if !ok {
			return false
		}
		cur = next
	}
	last := p[len(p)-1]
	if _, ok := cur[last]; !ok {
		return false
	}
	delete(cur, last)
	for i := len(parents) - 1; i >= 0 && len(cur) == 0; i-- {
		delete(parents[i], p[i])
		cur = parents[i]
	}
	return true
}

// DeepCopy copies maps and lists recursively; other values are returned as is.
func DeepCopy(v any) any {
	switch t := v.(type) {
	case map[string]any:
		return CopyMap(t)
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = DeepCopy(e)
		}
		return out
	default:
		return v
	}
}

// CopyMap deep-copies a tree. A nil map yields an empty map.
func CopyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, e := range m {
		out[k] = DeepCopy(e)
	}
	return out
}

// Hash returns a short digest of v's JSON form, so equal trees (and 1 vs 1.0) hash equally.
func Hash(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("hash value: %w", err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8]), nil
}

// Equal compares values by their Hash form.
func Equal(a, b any) bool {
	ha, errA := Hash(a)
	hb, errB := Hash(b)
	return errA == nil && errB == nil && ha == hb
}
