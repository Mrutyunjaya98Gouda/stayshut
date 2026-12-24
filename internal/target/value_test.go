package target

import (
	"fmt"
	"slices"
	"testing"
)

func TestPick(t *testing.T) {
	v := Decode([]byte(`{"a":[{"kind":"x","id":1},{"kind":"y","id":12345678901234567890}],"b":{"c":"d"},"n":null}`))
	for path, want := range map[string]string{"a.0.id": "1", "a.[kind=y].id": "12345678901234567890", "b.c": "d"} {
		if got, ok := Pick(v, path); !ok || fmt.Sprint(got) != want {
			t.Errorf("%s: %v %v", path, got, ok)
		}
	}
	for _, path := range []string{"", "x", "a.9.id", "a.-1", "a.x", "a.[kind=z].id", "b.c.d", "n", "b.[c=d]"} {
		if got, ok := Pick(v, path); ok {
			t.Errorf("%s: %v", path, got)
		}
	}
}

func TestLeaves(t *testing.T) {
	var got []string
	Leaves(Decode([]byte(`{"a":[1,{"b":"x"}],"c":true}`)), func(p string, v any) { got = append(got, fmt.Sprint(p, "=", v)) })
	slices.Sort(got)
	if want := []string{".a[].b=x", ".a[]=1", ".c=true"}; !slices.Equal(got, want) {
		t.Errorf("%v", got)
	}
}

func TestNames(t *testing.T) {
	for in, want := range map[string]string{"Categories": "category", "notes": "note", "class": "class", "time-entries": "time_entry", "": ""} {
		if got := Singular(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	if got := KindOf("/notes/{note}/comments/{id}"); got != "comment" {
		t.Error(got)
	}
}

func FuzzPick(f *testing.F) {
	f.Add([]byte(`{"a":[{"b":1}]}`), "a.[b=1].b")
	f.Fuzz(func(_ *testing.T, b []byte, path string) { Pick(Decode(b), path) })
}
