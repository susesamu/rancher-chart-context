package rules_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/susesamu/rancher-chart-context/rules"
)

// Every built-in rule must be documented in docs/rules.md, with its ID in backticks.
func TestEveryRuleIsDocumented(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "docs", "rules.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	for _, r := range rules.Default(rules.Options{EnableNewWindowsRules: true}) {
		if !strings.Contains(doc, "`"+r.ID()+"`") {
			t.Errorf("rule %q is not documented in docs/rules.md", r.ID())
		}
	}
}
