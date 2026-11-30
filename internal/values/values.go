// Package values implements path-based access to Helm values trees.
//
// A values tree is the JSON-compatible representation Helm uses: map[string]any for
// objects, []any for lists, and string/bool/float64/int/int64/nil for scalars.
// Paths are dotted ("global.cattle.clusterId"); a literal dot inside a key is written
// as "\." (e.g. `labels.app\.kubernetes\.io/name`).
package values

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Path is a parsed values path. Each element is one map key.
type Path []string

// ErrNotAMap is returned by Set when an intermediate path element exists but is not a map,
// so the value cannot be placed without overwriting user data.
var ErrNotAMap = errors.New("intermediate value is not a map")

// ParsePath parses a dotted path. Use `\.` for a literal dot and `\\` for a literal backslash.
// Empty paths and empty segments are rejected.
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

// MustParsePath is ParsePath for compile-time constant paths; it panics on error.
func MustParsePath(s string) Path {
	p, err := ParsePath(s)
	if err != nil {
		panic(err)
	}
	return p
}

// String renders the path back to its dotted, escaped form.
func (p Path) String() string {
	parts := make([]string, len(p))
	for i, seg := range p {
		seg = strings.ReplaceAll(seg, `\`, `\\`)
		parts[i] = strings.ReplaceAll(seg, ".", `\.`)
	}
	return strings.Join(parts, ".")
}

// Get returns the value at path and whether the key is present. A key holding nil is present.
func Get(tree map[string]any, p Path) (any, bool) {
	var cur any = tree
	for _, seg := range p {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = m[seg]
		if !ok {
			return nil, false
		}
	}
	return cur, true
}

// Has reports whether the key at path is present (even if its value is nil).
func Has(tree map[string]any, p Path) bool {
	_, ok := Get(tree, p)
	return ok
}

// Set stores a deep copy of v at path, creating intermediate maps as needed.
// An intermediate key that holds nil is replaced by a map. Any other non-map intermediate
// value yields ErrNotAMap and leaves the tree untouched.
func Set(tree map[string]any, p Path, v any) error {
	if len(p) == 0 {
		return errors.New("empty path")
	}
	// Check first so a failure never leaves partially created maps behind.
	var cur any = tree
	for _, seg := range p[:len(p)-1] {
		m := cur.(map[string]any)
		next, ok := m[seg]
		if !ok || next == nil {
			break
		}
		if _, isMap := next.(map[string]any); !isMap {
			return fmt.Errorf("set %s: %q: %w", p, seg, ErrNotAMap)
		}
		cur = next
	}

	m := tree
	for _, seg := range p[:len(p)-1] {
		next, ok := m[seg].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[seg] = next
		}
		m = next
	}
	m[p[len(p)-1]] = DeepCopy(v)
	return nil
}

// Delete removes the key at path. Parent maps left empty by the removal are pruned too,
// so deleting "global.cattle.url" from {global:{cattle:{url:x}}} leaves {}.
// Reports whether a key was removed.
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

// DeepCopy copies maps (map[string]any) and lists ([]any) recursively.
// Scalars are returned as is. Other container types are not expected in values trees
// and are returned unchanged.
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

// CopyMap deep-copies a values tree. A nil map yields an empty, non-nil map.
func CopyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, e := range m {
		out[k] = DeepCopy(e)
	}
	return out
}

// Hash returns a stable short digest of v. Map keys are sorted by encoding/json, so
// structurally equal values hash equally. Integers and equal floats (1 and 1.0) hash equally.
func Hash(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("hash value: %w", err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8]), nil
}

// Equal reports whether a and b are structurally equal values, using the same canonical
// form as Hash (so int 1 equals float64 1).
func Equal(a, b any) bool {
	ha, errA := Hash(a)
	hb, errB := Hash(b)
	return errA == nil && errB == nil && ha == hb
}
