package mods

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Unknown syntax and non-release versions are inconclusive. A warning needs
// a definite mismatch, not a failed attempt at parsing the loader's syntax.
type verdict int

const (
	unknown verdict = iota
	match
	mismatch
)

func decision(ok bool) verdict {
	if ok {
		return match
	}
	return mismatch
}

type version [4]int

func numericVersion(raw string) (version, bool) {
	var v version
	raw, _, _ = strings.Cut(strings.TrimPrefix(strings.TrimSpace(raw), "v"), "+")
	parts := strings.Split(raw, ".")
	if len(parts) > len(v) {
		return v, false
	}
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

func compareVersion(v version, predicate string) verdict {
	if predicate == "*" {
		return match
	}
	op := "="
	for _, prefix := range []string{">=", "<=", ">", "<", "=", "~", "^"} {
		if strings.HasPrefix(predicate, prefix) {
			op = prefix
			predicate = strings.TrimSpace(predicate[len(prefix):])
			break
		}
	}
	parts := strings.Split(predicate, ".")
	if op == "=" && len(parts) <= 4 && slices.Contains([]string{"x", "X", "*"}, parts[len(parts)-1]) {
		for i, s := range parts[:len(parts)-1] {
			n, err := strconv.Atoi(s)
			if err != nil {
				return unknown
			}
			if v[i] != n {
				return mismatch
			}
		}
		return match
	}
	want, ok := numericVersion(predicate)
	if !ok {
		return unknown
	}
	cmp := slices.Compare(v[:], want[:])
	switch op {
	case ">=":
		return decision(cmp >= 0)
	case ">":
		return decision(cmp > 0)
	case "<=":
		return decision(cmp <= 0)
	case "<":
		return decision(cmp < 0)
	case "~":
		return decision(cmp >= 0 && v[0] == want[0] && (len(parts) == 1 || v[1] == want[1]))
	case "^":
		return decision(cmp >= 0 && v[0] == want[0])
	default:
		return decision(cmp == 0)
	}
}

var operatorSpace = regexp.MustCompile(`([<>=~^])\s+`)

func versionMatch(raw string, ranges []string) verdict {
	v, ok := numericVersion(raw)
	result := mismatch
	if len(ranges) == 0 {
		return unknown
	}
	for _, alternative := range ranges {
		for _, expr := range strings.Split(alternative, "||") {
			expr = strings.TrimSpace(expr)
			if expr == "*" || expr == "" {
				return match
			}
			if !ok {
				return unknown
			}
			switch matchRange(v, expr) {
			case match:
				return match
			case unknown:
				result = unknown
			}
		}
	}
	return result
}

func matchRange(v version, expr string) verdict {
	if expr[0] == '[' || expr[0] == '(' {
		end := expr[len(expr)-1]
		if len(expr) < 3 || (end != ']' && end != ')') {
			return unknown
		}
		lo, hi, pair := strings.Cut(expr[1:len(expr)-1], ",")
		if !pair {
			if expr[0] == '[' && end == ']' {
				return compareVersion(v, lo)
			}
			return unknown
		}
		if strings.Contains(hi, ",") {
			return unknown
		}
		if lo != "" {
			op := ">"
			if expr[0] == '[' {
				op = ">="
			}
			if lower := compareVersion(v, op+lo); lower != match {
				return lower
			}
		}
		if hi == "" {
			return match
		}
		op := "<"
		if end == ']' {
			op = "<="
		}
		return compareVersion(v, op+hi)
	}
	expr = operatorSpace.ReplaceAllString(expr, "$1")
	for _, part := range strings.Fields(strings.ReplaceAll(expr, ",", " ")) {
		if check := compareVersion(v, part); check != match {
			return check
		}
	}
	return match
}
