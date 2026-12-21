package studio

import "strings"

type MatchKind uint8

const (
	Exact MatchKind = iota + 1
	Prefix
	Suffix
	Contains
)

type Rule struct {
	Kind MatchKind
	Name string
}

// Match order is part of the public catalog and parameter validation contract.
// Ties for wildcard rules keep the first row in the supplied order.
func Match(rules []Rule, name string) int {
	for _, kind := range []MatchKind{Exact, Prefix, Suffix, Contains} {
		for i, rule := range rules {
			if rule.Kind != kind {
				continue
			}
			if (kind == Exact && rule.Name == name) ||
				(kind == Prefix && strings.HasPrefix(name, rule.Name)) ||
				(kind == Suffix && strings.HasSuffix(name, rule.Name)) ||
				(kind == Contains && strings.Contains(name, rule.Name)) {
				return i
			}
		}
	}
	return -1
}

// Index keeps exact metadata even without an active ability. This preserves
// validation of malformed entries and last-exact-wins on historical duplicates.
func Index(rules []Rule, names []string) map[string]int {
	rows := make(map[string]int, len(rules))
	for i, rule := range rules {
		if rule.Kind == Exact {
			rows[rule.Name] = i
		}
	}
	seen := make(map[string]bool)
	for _, name := range names {
		if _, ok := rows[name]; ok || seen[name] {
			continue
		}
		seen[name] = true
		if i := Match(rules, name); i >= 0 {
			rows[name] = i
		}
	}
	return rows
}
