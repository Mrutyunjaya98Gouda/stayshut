package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const good = `
version: 1
api: /openapi.json
old: {start: [a, "{port}"]}
new: {start: [b, "{port}"]}
everyone: {login: {do: POST /login, body: {name: "{name}"}}, token: t}
people: {zoe: {}, adam: {headers: {X-Key: k}}, bert: {basic: pw}}
sets: {mine: zoe, adam: adam}
samples: [{do: POST /notes, body: {title: $text}}]
`

func TestParse(t *testing.T) {
	c, err := Parse([]byte(good))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(c.People.Keys, " "); got != "zoe adam bert" {
		t.Errorf("the order of the people is %s", got)
	}
	if c.People.Map["zoe"].Login == nil || c.People.Map["adam"].Login != nil {
		t.Error("everyone was not filled in, or replaced what a person has")
	}
	if len(c.Targets) != 1 || c.Targets[0] != "mine" {
		t.Errorf("targets %v", c.Targets)
	}
	if c.Owner("mine") != "zoe" || c.Owner("bert") != "bert" {
		t.Error("wrong owner")
	}
}

func TestRefused(t *testing.T) {
	for _, x := range []struct{ old, new, want string }{
		{"version: 1", "version: 2", "version must be 1"},
		{"api: /openapi.json", "", "api is missing"},
		{`[a, "{port}"]`, "[]", "old.start is missing"},
		{`[b, "{port}"]`, "[b]", "{port} must appear"},
		{"new: {", "new: {save: [x], ", "save and restore belong together"},
		{"zoe: {}, ", "zoe: {}, zoe: {}, ", "appears twice"},
		{"zoe: {}", "zoe: {tokn: x}", "tokn"},
		{"zoe: {}", "zoe2: {}", "small letters"},
		{"zoe: {}", "nobody: {}", "small letters"},
		{", token: t", "", "needs token"},
		{"mine: zoe", "mine: carl", "not in people"},
		{"mine: zoe", "adam: zoe", "twice"},
		{"mine: zoe, adam: adam", "bert: zoe", "does not own it"},
		{"samples:", "targets: [x]\nsamples:", "not in sets"},
		{"POST /notes", "POST notes", "must look like"},
		{"POST /notes", "BREW /notes", "unknown method"},
		{"{do: POST /notes", "{as: carl, do: POST /notes", "not in people"},
		{"samples:", "links: [{do: GET /x}]\nsamples:", "needs as"},
		{"samples:", "accept: [{do: GET /x}]\nsamples:", "reason"},
		{"samples:", "queries: [GET /x]\nsamples:", "must look like"},
		{"samples:", "typo: 1\nsamples:", "typo"},
		{"login: {do: POST /login", "login: {as: bert, do: POST /login", "must be named before"},
	} {
		text := strings.Replace(good, x.old, x.new, 1)
		if text == good {
			t.Fatalf("%q is not in the example", x.old)
		}
		if _, err := Parse([]byte(text)); err == nil || !strings.Contains(err.Error(), x.want) {
			t.Errorf("%s: got %v, want %q", x.new, err, x.want)
		}
	}
}

func TestLoad(t *testing.T) {
	f := filepath.Join(t.TempDir(), "s.yaml")
	if err := os.WriteFile(f, []byte(good), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(f)
	if err != nil || c.Dir != filepath.Dir(f) {
		t.Errorf("%v %v", c, err)
	}
	if _, err := Load(f + "x"); err == nil {
		t.Error("a missing file was read")
	}
}

func TestMatch(t *testing.T) {
	for _, x := range []struct {
		pattern string
		want    bool
	}{
		{"GET /notes/{note}/files", true}, {"GET /notes/{}/files", true}, {"get /notes/{x}/files", true}, {"* /notes/*", true}, {"/notes/*", true},
		{"POST /notes/{note}/files", false}, {"GET /notes/{note}", false}, {"GET /notes", false}, {"", false}, {"GET /notes/.*", false}, {"a b c", false},
	} {
		if Match(x.pattern, "GET", "/notes/{id}/files") != x.want {
			t.Errorf("%q: not %v", x.pattern, x.want)
		}
	}
}

func TestKind(t *testing.T) {
	c := &Config{Kinds: map[string]string{"id": "note", "* /files/{} id": "file"}}
	for path, want := range map[string]string{"/files/{id}": "file", "/other/{id}": "note"} {
		if k, ok := c.Kind("GET", path, "id"); !ok || k != want {
			t.Errorf("%s: %q", path, k)
		}
	}
	if _, ok := c.Kind("GET", "/x", "other"); ok {
		t.Error("made up a kind")
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(good))
	f.Add([]byte("people: &a {b: *a}"))
	f.Fuzz(func(t *testing.T, b []byte) {
		c, err := Parse(b)
		if err == nil && (len(c.People.Keys) == 0 || len(c.Targets) == 0) {
			t.Error("accepted without people or targets")
		}
	})
}
