package target

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Mrutyunjaya98Gouda/stayshut/internal/config"
	"github.com/Mrutyunjaya98Gouda/stayshut/internal/spec"
)

func side(t *testing.T, h http.HandlerFunc) *Side {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	return &Side{base: "/api", proc: &Process{port: port}, headers: map[string]http.Header{"rita": {"X-Who": {"rita"}}}, client: srv.Client(), texts: map[string]int{}, times: map[string]int{}, Spec: &spec.Spec{Ops: []spec.Op{{Method: "POST", Path: "/files/{name}"}}}, Known: map[string]map[string]Recorded{}, Secrets: map[string]Text{}, Texts: map[string]Text{}, cfg: &config.Config{}}
}

func TestCall(t *testing.T) {
	var form url.Values
	var file, who, origin, path string
	s := side(t, func(w http.ResponseWriter, r *http.Request) {
		who, origin, path = r.Header.Get("X-Who"), r.Header.Get("Origin"), r.URL.String()
		form, file = nil, ""
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Error(err)
			}
			f, h, err := r.FormFile("pic")
			if err != nil {
				t.Error(err)
				return
			}
			b, _ := io.ReadAll(f)
			file = h.Filename + " " + string(b[:4])
		} else if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		form = r.PostForm
	})
	if _, err := s.Call(context.Background(), "rita", "GET", "/x?a=b", Recorded{}); err != nil || who != "rita" || origin != Elsewhere || path != "/api/x?a=b" {
		t.Errorf("%v %q %q %q", err, who, origin, path)
	}
	if _, err := s.Call(context.Background(), "nobody", "POST", "/x", Recorded{Form: url.Values{"a": {"b c"}}}); err != nil || who != "" || origin != "" || form.Get("a") != "b c" {
		t.Errorf("%v %q %q %v", err, who, origin, form)
	}
	if _, err := s.Call(context.Background(), "rita", "POST", "/x", Recorded{Form: url.Values{"a": {"b"}}, Upload: map[string]string{"pic": "png"}}); err != nil || file != "sample.png \x89PNG" || form.Get("a") != "b" {
		t.Errorf("%v %q %v", err, file, form)
	}
}

// The program must never lead StayShut to another computer.
func TestNoRedirect(t *testing.T) {
	s := side(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://192.0.2.1/", http.StatusFound)
	})
	s.client.CheckRedirect = noRedirect
	r, err := s.Call(context.Background(), "rita", "GET", "/x", Recorded{})
	if err != nil || r.Status != 302 {
		t.Errorf("%v %v", r.Status, err)
	}
}

func TestBusy(t *testing.T) {
	n := 0
	s := side(t, func(w http.ResponseWriter, _ *http.Request) {
		if n++; n < 3 {
			w.WriteHeader(500)
		}
	})
	if r, err := s.Call(context.Background(), "rita", "GET", "/x", Recorded{}); err != nil || r.Status != 200 {
		t.Errorf("%v %v", r.Status, err)
	}
}

// The two versions must give a random value the same name, whatever the order
// of the fields, and two values from the same kind of request different names.
func TestSecretNames(t *testing.T) {
	want := map[string]Text{
		"aaaaaaaaaaaaaaaaaaaa1": {"rita", "POST /files/{} .commit.sha"},
		"aaaaaaaaaaaaaaaaaaaa2": {"rita", "POST /files/{} .commit.sha (2)"},
	}
	for range 30 {
		n := 0
		s := side(t, func(w http.ResponseWriter, r *http.Request) {
			n++
			fmt.Fprintf(w, `{"last":{"sha":"aaaaaaaaaaaaaaaaaaaa%d"},"commit":{"sha":"aaaaaaaaaaaaaaaaaaaa%d"}}`, n, n)
		})
		for _, f := range []string{"a", "b"} {
			if _, _, err := s.do(context.Background(), config.Step{Do: "POST /files/" + f}, "rita", "rita", true); err != nil {
				t.Fatal(err)
			}
		}
		if !maps.Equal(s.Secrets, want) {
			t.Fatal(s.Secrets)
		}
	}
}

func TestFill(t *testing.T) {
	s := side(t, nil)
	s.Objects = []Object{{Kind: "note", Set: "mine", ID: "n1"}, {Kind: "note", Set: "mine", ID: "n2"}, {Kind: "note", Set: "other", ID: 7}}
	for _, x := range []struct {
		in   string
		want any
	}{
		{"{note}", "n1"}, {"{other.note}", 7}, {"/a/{note}/{other.note}", "/a/n1/7"}, {"{name}", "zoe"}, {"$text", "ssmine001x"}, {"$email", "ssmine002x@example.invalid"}, {"{other.text}!", "ssother001x!"}, {"", ""}, {"{ }", "{ }"},
	} {
		if got, err := s.fill(x.in, "zoe", "mine"); err != nil || got != x.want {
			t.Errorf("%q: %v %v", x.in, got, err)
		}
	}
	for _, bad := range []string{"{none}", "{other.none}"} {
		if _, err := s.fill(bad, "zoe", "mine"); err == nil {
			t.Errorf("%q was filled", bad)
		}
	}
	if _, err := s.fill("$text", "zoe", ""); err == nil {
		t.Error("a text without an owner")
	}
}

func TestCopyDir(t *testing.T) {
	from, to := t.TempDir(), filepath.Join(t.TempDir(), "x")
	if err := os.MkdirAll(filepath.Join(from, "a/b"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(from, "a/b/c"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("b/c", filepath.Join(from, "a/l")); err != nil {
		t.Fatal(err)
	}
	if err := copyDir(from, to); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(to, "a/l")); err != nil || string(b) != "x" {
		t.Errorf("%q %v", b, err)
	}
	if i, err := os.Stat(filepath.Join(to, "a/b/c")); err != nil || i.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", i, err)
	}
}

// Secrets of the caller, such as the address of a real database, stay out.
func TestEnvironment(t *testing.T) {
	t.Setenv("DATABASE_URL", "real")
	t.Setenv("WANTED", "yes")
	p, err := newProcess(&config.Config{Pass: []string{"WANTED"}, Env: map[string]string{"A": "all {port}", "B": "all"}}, config.Program{Env: map[string]string{"B": "own"}}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	env := strings.Join(p.command([]string{"true"}).Env, "\n") + "\n"
	for _, want := range []string{"WANTED=yes\n", "A=all " + strconv.Itoa(p.port) + "\n", "B=own\n", "PATH="} {
		if !strings.Contains(env, want) {
			t.Errorf("%q is missing", want)
		}
	}
	if strings.Contains(env, "DATABASE_URL") {
		t.Error("the whole environment was passed on")
	}
}

// An answer without an end stops the comparison. The message must say where.
func TestEndlessAnswer(t *testing.T) {
	s := side(t, func(w http.ResponseWriter, r *http.Request) {
		for r.Context().Err() == nil {
			_, _ = w.Write([]byte(": still here\n"))
			w.(http.Flusher).Flush()
			time.Sleep(10 * time.Millisecond)
		}
	})
	s.client.Timeout = 200 * time.Millisecond
	if _, err := s.Call(t.Context(), "rita", "GET", "/events", Recorded{}); err == nil || !strings.Contains(err.Error(), "/events") || !strings.Contains(err.Error(), "skip") {
		t.Errorf("got %v", err)
	}
}

func TestHugeAnswer(t *testing.T) {
	s := side(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, maxAnswer+5)) })
	if _, err := s.Call(t.Context(), "rita", "GET", "/dump", Recorded{}); err == nil || !strings.Contains(err.Error(), "/dump") {
		t.Errorf("got %v", err)
	}
}

func TestTooManyRequests(t *testing.T) {
	s := side(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) })
	if _, err := s.Call(t.Context(), "rita", "GET", "/notes", Recorded{}); err == nil || !strings.Contains(err.Error(), "429") {
		t.Errorf("got %v", err)
	}
}

// Whatever the description of the program says, nobody else is asked.
func TestOnlyThisComputer(t *testing.T) {
	asked := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	defer other.Close()
	s := side(t, func(http.ResponseWriter, *http.Request) {})
	s.base = "@" + strings.TrimPrefix(other.URL, "http://")
	if _, err := s.Call(t.Context(), "rita", "GET", "/notes", Recorded{}); err == nil || asked {
		t.Errorf("another address was asked: %v, %v", asked, err)
	}
}

// Some programs call a thing "notes/5" and answer at /notes/5. And a random
// value counts wherever it is written.
func TestLongNames(t *testing.T) {
	const key = "k3y-aBcDeFgHiJkLmNoP"
	var got []string
	s := side(t, func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.String())
		_, _ = w.Write([]byte(`{"name":"folders/7/notes/` + key + `","link":"http://127.0.0.1:1/share/` + key + `x"}`))
	})
	add := config.Step{Do: "POST /folders/7/notes?note_name=$text", ID: "name"}
	if err := s.step(t.Context(), add, "rita", "rita"); err != nil {
		t.Fatal(err)
	}
	if err := s.step(t.Context(), config.Step{Do: "PATCH /folders/7/notes/{note}?mask=title&again={note}"}, "rita", "rita"); err != nil {
		t.Fatal(err)
	}
	want := []string{"/api/folders/7/notes?note_name=ssrita001x", "/api/folders/7/notes/" + key + "?mask=title&again=folders/7/notes/" + key}
	if !slices.Equal(got, want) {
		t.Errorf("asked for %q", got)
	}
	if s.Secrets[key].Set != "rita" || s.Secrets[key+"x"].Set != "rita" {
		t.Errorf("secrets %v", s.Secrets)
	}
	if k := s.Known["POST /folders/7/notes"]["rita"]; k.Query == "" {
		t.Errorf("the query is forgotten: %v", s.Known)
	}
}

// A leftover of the program keeps the changed data. A second try must not
// take its answer for that of a fresh start.
func TestLeftover(t *testing.T) {
	p, err := newProcess(&config.Config{Dir: t.TempDir()}, config.Program{Start: []string{"sleep", "60"}}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p.port))
	if err != nil {
		t.Fatal(err)
	}
	left := &http.Server{ReadHeaderTimeout: time.Second}
	go func() { _ = left.Serve(l) }()
	defer func() { _ = left.Close() }()
	if err := p.start(t.Context(), time.Second); err != nil {
		t.Fatal(err)
	}
	if err := copyDir(filepath.Join(p.dir, "live"), filepath.Join(p.dir, "saved")); err != nil {
		t.Fatal(err)
	}
	if err := p.restore(t.Context()); !errors.Is(err, errAlive) {
		t.Errorf("got %v", err)
	}
	if p.cmd != nil {
		_ = p.stop(t.Context(), true)
	}
}
