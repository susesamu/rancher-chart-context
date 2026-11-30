package rules

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var quantityRe = regexp.MustCompile(`^([0-9.]+)\s*([A-Za-z]?)(i?)$`)

// parseQuantity parses amounts like the UI's parseSi: "4500m" = 4.5, "4000Mi" = 4000*2^20,
// "1G" = 1e9. m/u/n/... divide, K/M/G/... multiply, by 1000 or by 1024 with "i".
func parseQuantity(s string) (float64, error) {
	m := quantityRe.FindStringSubmatch(strings.ReplaceAll(strings.TrimSpace(s), ",", ""))
	if m == nil {
		return 0, fmt.Errorf("invalid quantity %q", s)
	}
	val, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, fmt.Errorf("invalid quantity %q: %w", s, err)
	}
	unit, binary := m[2], m[3] == "i"
	if unit == "" {
		if binary {
			return 0, fmt.Errorf("invalid quantity %q", s)
		}
		return val, nil
	}
	base := 1000.0
	if binary {
		base = 1024
	}
	if exp := strings.Index("munpfazy", unit); exp >= 0 {
		return val / math.Pow(base, float64(exp+1)), nil
	}
	if exp := strings.Index("KMGTPEZY", strings.ToUpper(unit)); exp >= 0 {
		return val * math.Pow(base, float64(exp+1)), nil
	}
	return 0, fmt.Errorf("invalid quantity %q: unknown unit %q", s, unit)
}
