package target

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

//go:embed sample.png
var png []byte

// Decode reads JSON and keeps numbers as they were written. Anything else is nil.
func Decode(b []byte) any {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return nil
	}
	return v
}

// Leaves visits every simple value with its place, such as .notes[].title.
func Leaves(v any, f func(path string, v any)) { leaves(v, "", f) }

func leaves(v any, p string, f func(string, any)) {
	switch x := v.(type) {
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(x)) { // always the same order, names depend on it
			leaves(x[k], p+"."+k, f)
		}
	case []any:
		for _, y := range x {
			leaves(y, p+"[]", f)
		}
	default:
		f(p, v)
	}
}

// Pick follows a path such as "data.0.id" or "[kind=board].id".
func Pick(v any, path string) (any, bool) {
	for _, k := range strings.Split(path, ".") {
		if c, ok := strings.CutPrefix(k, "["); ok {
			field, want, _ := strings.Cut(strings.TrimSuffix(c, "]"), "=")
			l, _ := v.([]any)
			found := false
			for _, e := range l {
				if o, ok := e.(map[string]any); ok && fmt.Sprint(o[field]) == want {
					v, found = e, true
					break
				}
			}
			if !found {
				return nil, false
			}
			continue
		}
		switch x := v.(type) {
		case map[string]any:
			y, ok := x[k]
			if !ok {
				return nil, false
			}
			v = y
		case []any:
			i, err := strconv.Atoi(k)
			if err != nil || i < 0 || i >= len(x) {
				return nil, false
			}
			v = x[i]
		default:
			return nil, false
		}
	}
	return v, v != nil
}

// Singular turns "categories" into "category".
func Singular(s string) string {
	s = strings.ReplaceAll(strings.ToLower(s), "-", "_")
	switch {
	case strings.HasSuffix(s, "ies"):
		return s[:len(s)-3] + "y"
	case strings.HasSuffix(s, "s") && !strings.HasSuffix(s, "ss"):
		return s[:len(s)-1]
	}
	return s
}

// KindOf names the kind of thing that an address is about.
func KindOf(path string) string {
	k := ""
	for _, p := range strings.Split(path, "/") {
		if p != "" && !strings.HasPrefix(p, "{") {
			k = p
		}
	}
	return Singular(k)
}
