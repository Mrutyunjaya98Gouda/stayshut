package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mrutyunjaya98Gouda/stayshut/internal/config"
)

// The demo starts this very program again as the server.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "demo-server" {
		main()
	}
	os.Exit(m.Run())
}

func call(args ...string) (code int, out, errOut string) {
	var o, e bytes.Buffer
	code = run(context.Background(), args, &o, &e)
	return code, o.String(), e.String()
}

func TestCommands(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, x := range []struct {
		args string
		code int
		want string
	}{
		{"", 2, "stayshut init"},
		{"help", 0, "Exit codes"},
		{"version", 0, "stayshut "},
		{"fly", 2, "unknown command"},
		{"run", 2, "stayshut.yaml"},
		{"run --workers 0", 2, "1 to 32"},
		{"run --fast", 2, "not defined"},
		{"run extra", 2, "unexpected"},
		{"demo window", 2, "unknown door"},
		{"demo-server", 2, "only for the demo"},
	} {
		code, out, errOut := call(strings.Fields(x.args)...)
		if code != x.code || !strings.Contains(out+errOut, x.want) {
			t.Errorf("%q: %d %s%s", x.args, code, out, errOut)
		}
	}
}

func TestInit(t *testing.T) {
	t.Chdir(t.TempDir())
	if code, _, e := call("init"); code != 0 {
		t.Fatal(e)
	}
	if _, err := config.Load("stayshut.yaml"); err != nil {
		t.Errorf("the starter file is refused: %v", err)
	}
	if code, _, _ := call("init"); code != 2 {
		t.Error("it wrote over a file")
	}
}

func TestDemo(t *testing.T) {
	code, out, e := call("demo", "delete")
	if code != 1 || !strings.Contains(out, "DELETE /notes/{note}") || !strings.Contains(out, "Result: 1 opened.") {
		t.Errorf("%d %s %s", code, out, e)
	}
}

func TestRun(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	text, err := os.ReadFile("../../internal/demo/stayshut.yaml")
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, doors string) string {
		f := filepath.Join(dir, name)
		if err := os.WriteFile(f, []byte(strings.Replace(string(text), "version: 1\n", "version: 1\nenv: {STAYSHUT: "+self+", STAYSHUT_FLAWS: "+doors+"}\n", 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	js, sarif := filepath.Join(dir, "r.json"), filepath.Join(dir, "r.sarif")
	code, out, e := call("run", "--config", write("a.yaml", "move"), "--json", js, "--sarif", sarif, "--all")
	if code != 1 || !strings.Contains(out, "PUT /notes/{note}") {
		t.Errorf("%d %s %s", code, out, e)
	}
	for _, f := range []string{js, sarif} {
		b, err := os.ReadFile(f)
		if err != nil || !json.Valid(b) {
			t.Errorf("%s: %v", f, err)
		}
	}
	code, out, e = call("run", "--config", write("b.yaml", ""), "--json", "-")
	if code != 0 || !json.Valid([]byte(out)) {
		t.Errorf("%d %s %s", code, out, e)
	}
	code, out, e = call("run", "--config", write("d.yaml", "delete"), "--only", "GET /notes*", "--only", "* /folders*")
	if code != 0 || !strings.Contains(out, "5 operations") || !strings.Contains(out, "Skipped") {
		t.Errorf("%d %s %s", code, out, e)
	}
	code, out, e = call("check", "--config", write("e.yaml", "header"))
	if code != 0 {
		t.Errorf("a check that names no opened door ends with %d %s %s", code, out, e)
	}
	code, out, e = call("check", "--config", write("c.yaml", ""))
	if code != 0 || !strings.Contains(out, "so they can be tested: 11") {
		t.Errorf("%d %s %s", code, out, e)
	}
}
