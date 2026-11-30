package rules

import (
	"math"
	"testing"
)

func TestParseQuantity(t *testing.T) {
	for in, want := range map[string]float64{
		"2":       2,
		"4500m":   4.5,
		"500u":    0.0005,
		"1K":      1000,
		"1k":      1000,
		"1Ki":     1024,
		"4000Mi":  4000 * (1 << 20),
		"1G":      1e9,
		"1.5Gi":   1.5 * (1 << 30),
		"1,000Mi": 1000 * (1 << 20),
		" 3 ":     3,
	} {
		got, err := parseQuantity(in)
		if err != nil || math.Abs(got-want) > 1e-9*math.Max(1, want) {
			t.Errorf("parseQuantity(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "abc", "1Xi", "1i", "1Q", "-1"} {
		if _, err := parseQuantity(bad); err == nil {
			t.Errorf("parseQuantity(%q) should fail", bad)
		}
	}
}
