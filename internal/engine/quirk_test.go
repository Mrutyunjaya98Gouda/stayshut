package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mrutyunjaya98Gouda/stayshut/internal/config"
	"github.com/Mrutyunjaya98Gouda/stayshut/internal/demo"
	"github.com/Mrutyunjaya98Gouda/stayshut/internal/spec"
	"github.com/Mrutyunjaya98Gouda/stayshut/internal/target"
)

// quirks puts habits of real programs in front of the demo server. None of
// them is a door, but each could hide one or look like one.
func quirks(dir string, on []string) (http.Handler, error) {
	has := func(q string) bool { return slices.Contains(on, q) }
	var flaws []string
	for _, q := range on {
		if _, ok := demo.Flaws[q]; ok {
			flaws = append(flaws, q)
		}
	}
	inner, err := demo.New(dir, flaws)
	if err != nil {
		return nil, err
	}
	var mu sync.Mutex
	count := 0
	// Every fifth start goes half wrong: only the description is served.
	half := false
	if has("half") {
		at := filepath.Join(os.Getenv("STARTS"), "n")
		b, _ := os.ReadFile(at)
		_ = os.WriteFile(at, append(b, 'x'), 0o600)
		half = len(b)%5 == 4
	}
	fresh := map[string]bool{} // logins that this process has seen
	gone := filepath.Join(dir, "logged-out")
	ask := func(r *http.Request, method, path string) *httptest.ResponseRecorder {
		q := httptest.NewRequest(method, path, nil)
		q.Header = r.Header
		w := httptest.NewRecorder()
		inner.ServeHTTP(w, q)
		return w
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		auth := r.Header.Get("Authorization")
		answer := func(status int, v any) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(v)
		}
		if r.URL.Path == "/openapi.json" {
			var doc map[string]any
			_ = json.Unmarshal(ask(r, "GET", "/openapi.json").Body.Bytes(), &doc)
			paths := doc["paths"].(map[string]any)
			get := func(params ...any) map[string]any {
				return map[string]any{"get": map[string]any{"parameters": params}}
			}
			paths["/about"] = get()
			if has("archive") || has("archivedoor") {
				paths["/notes/{note}/archive"] = get()
				paths["/notes/{note}/secret"] = get()
			}
			if has("logout") {
				paths["/account/logout"] = get()
			}
			if has("query") || has("querydoor") {
				paths["/export"] = get(map[string]any{"name": "note_id", "in": "query", "schema": map[string]any{"type": "integer"}})
			}
			answer(200, doc)
			return
		}
		if half {
			answer(503, "not ready")
			return
		}
		if count++; has("limit") && count > 40 {
			answer(429, "slow down")
			return
		}
		if has("memory") {
			if r.URL.Path == "/login" {
				rec := httptest.NewRecorder()
				inner.ServeHTTP(rec, r)
				var a struct {
					Token string `json:"token"`
				}
				_ = json.Unmarshal(rec.Body.Bytes(), &a)
				fresh["Bearer "+a.Token] = true
				answer(rec.Code, a)
				return
			}
			if !fresh[auth] {
				r.Header.Del("Authorization")
			}
		}
		if b, err := os.ReadFile(gone); err == nil && auth != "" && strings.Contains(string(b), auth) {
			r.Header.Del("Authorization")
		}
		if id, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/notes/"), "/archive"); ok { // whoever may read it may do this
			got := ask(r, "GET", "/notes/"+id)
			if got.Code == 200 {
				_ = os.WriteFile(filepath.Join(dir, "archived-"+id), nil, 0o600)
			}
			answer(got.Code, "done")
			return
		}
		if id, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/notes/"), "/"); id != "" {
			if _, err := os.Stat(filepath.Join(dir, "archived-"+id)); err == nil {
				answer(404, "archived")
				return
			}
			if strings.HasSuffix(r.URL.Path, "/secret") { // the door: readers see it too
				var n struct{ Readers []string }
				got := ask(r, "GET", "/notes/"+id)
				_ = json.Unmarshal(got.Body.Bytes(), &n)
				if got.Code == 200 && len(n.Readers) == 0 && !has("archivedoor") && ask(r, "PUT", "/notes/"+id).Code != 200 {
					got.Code = 403
				}
				answer(got.Code, "only for the owner")
				return
			}
		}
		switch r.URL.Path {
		case "/about":
			answer(200, "a notes server")
		case "/account/logout":
			f, err := os.OpenFile(gone, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
			if err == nil {
				_, _ = fmt.Fprintln(f, auth)
				_ = f.Close()
			}
			answer(200, "bye")
		case "/export":
			id := r.URL.Query().Get("note_id")
			if ask(r, "GET", "/notes").Code != 200 {
				answer(401, "log in")
				return
			}
			if id == "" {
				answer(200, []any{})
				return
			}
			got := ask(r, "GET", "/notes/"+id)
			if b, err := os.ReadFile(filepath.Join(dir, "notes.json")); err == nil && has("querydoor") {
				var s struct{ Notes map[string]any }
				_ = json.Unmarshal(b, &s)
				answer(200, s.Notes[id])
				return
			}
			w.WriteHeader(got.Code)
			_, _ = w.Write(got.Body.Bytes())
		default:
			inner.ServeHTTP(w, r)
		}
	}), nil
}

func serveQuirks(port, dir string, on []string) error {
	h, err := quirks(dir, on)
	if err != nil {
		return err
	}
	s := &http.Server{Addr: "127.0.0.1:" + port, Handler: h, ReadHeaderTimeout: 5 * time.Second}
	return s.ListenAndServe()
}

// quirky compares two quirky servers.
func quirky(t *testing.T, change func(*config.Config), old, fresh string) (*Result, error) {
	t.Helper()
	c, err := config.Parse(demo.Config)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		p  *config.Program
		on string
	}{{&c.Old, old}, {&c.New, fresh}} {
		x.p.Start = []string{"sh", "-c", `exec "$STAYSHUT" quirk-server "$1" "$2" "$QUIRKS"`, "sh", "{port}", "{dir}"}
		x.p.Env = map[string]string{"STAYSHUT": os.Args[0], "QUIRKS": x.on}
	}
	if change != nil {
		change(c)
	}
	return Run(context.Background(), c, Options{Workers: 1, Temp: t.TempDir(), Log: func(s string) { t.Log(s) }})
}

// In each of these, nearly nothing was compared although the program answers.
// The result must not look like closed doors.
func TestNoFalseCalm(t *testing.T) {
	ext := t.TempDir()
	for name, x := range map[string]struct {
		old, fresh, want string
		change           func(*config.Config)
	}{
		"both versions limit the number of requests": {old: "limit", fresh: "limit,list", want: "429"},
		"logins do not outlive a restart":            {old: "memory", fresh: "memory,list", want: "login"},
		"the data is outside of the folder": {fresh: "delete", want: "{dir}", change: func(c *config.Config) {
			for i, p := range []*config.Program{&c.Old, &c.New} {
				d := filepath.Join(ext, fmt.Sprint(i))
				if err := os.MkdirAll(d, 0o700); err != nil {
					t.Fatal(err)
				}
				p.Start[len(p.Start)-1] = d
			}
		}},
		"a part of the program is not ended": {fresh: "list", want: "still answers", change: func(c *config.Config) {
			for _, p := range []*config.Program{&c.Old, &c.New} {
				p.Start[2] = `setsid timeout 40 "$STAYSHUT" quirk-server "$1" "$2" "$QUIRKS" & wait`
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, err := quirky(t, x.change, x.old, x.fresh)
			if err == nil {
				t.Fatalf("no error; opened %v, %d tested, %d not, unproven %v", sums(r.Opened), len(r.Tested), len(r.Untested), r.Unproven)
			}
			t.Log(err)
			if !strings.Contains(err.Error(), x.want) {
				t.Errorf("the error does not help: %v", err)
			}
		})
	}
}

// Reading an address can end the login too. Later requests must not suffer.
func TestLogoutByReading(t *testing.T) {
	t.Parallel()
	r, err := quirky(t, nil, "logout", "logout,anonymous,list")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"read rita GET /notes", "read stan GET /notes/{note}", "read stan GET /notes/{note}/comments/{comment}"} {
		if !slices.Contains(sums(r.Opened), want) {
			t.Errorf("missing %s in %v", want, sums(r.Opened))
		}
	}
	if len(r.Untested) > 0 {
		t.Errorf("not tested: %v", r.Untested)
	}
}

// One failed start among many must not throw the whole comparison away.
func TestOneBadStart(t *testing.T) {
	t.Parallel()
	mark := filepath.Join(t.TempDir(), "failed")
	r, err := quirky(t, func(c *config.Config) {
		c.New.Start[2] = `if [ -f "$2/notes.json" ] && mkdir "$MARK" 2>/dev/null; then exit 1; fi; ` + c.New.Start[2]
		c.New.Env["MARK"] = mark
	}, "", "list")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mark); err != nil || len(r.Opened) == 0 {
		t.Errorf("%v, opened %v", err, sums(r.Opened))
	}
}

// After a start that went half wrong, everything fails. That is no refusal.
func TestHalfStart(t *testing.T) {
	t.Parallel()
	starts := t.TempDir()
	r, err := quirky(t, func(c *config.Config) { c.New.Env["STARTS"] = starts }, "", "half,delete,list")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"read rita GET /notes", "read stan GET /notes", "write rita DELETE /notes/{note}", "write stan DELETE /notes/{note}"}
	if got := sums(r.Opened); !slices.Equal(got, want) || len(r.Unclear) > 0 {
		dump(t, r)
		t.Errorf("opened %v", got)
	}
}

// Reading can also take a thing away from everybody. An opening that exists
// only for this thing must still be found.
func TestArchiveByReading(t *testing.T) {
	t.Parallel()
	r, err := quirky(t, nil, "archive", "archivedoor")
	if err != nil {
		t.Fatal(err)
	}
	if got := sums(r.Opened); !slices.Equal(got, []string{"read rita GET /notes/{note}/secret"}) {
		dump(t, r)
		t.Errorf("opened %v", got)
	}
}

func TestAsks(t *testing.T) {
	e := &engine{cfg: &config.Config{Kinds: map[string]string{"parent": "note", "mode": "=x"}}}
	p := pool{{"note", "private"}: {1, 2}, {"folder", "private"}: {"f", "g"}}
	for _, x := range []struct {
		op   spec.Op
		want []string
	}{
		{spec.Op{Method: "GET", Path: "/export", Asks: []string{"noteId", "page", "folder", "parent", "mode", "user_id"}}, []string{"noteId=1", "folder=f", "parent=1", "folder=f&noteId=1&parent=1"}},
		{spec.Op{Method: "GET", Path: "/notes", Asks: []string{"id"}}, []string{"id=1"}},
		{spec.Op{Method: "DELETE", Path: "/notes/{note}/links", Asks: []string{"note_id"}}, []string{"note_id=1"}},
		{spec.Op{Method: "POST", Path: "/notes", Asks: []string{"note_id", "folder_id"}}, []string{"folder_id=f"}},
	} {
		var got []string
		for _, a := range e.asks(p, x.op, "private", "rita") {
			got = append(got, a.query[0])
		}
		if !slices.Equal(got, x.want) {
			t.Errorf("%s %s: %q", x.op.Method, x.op.Path, got)
		}
	}
}

func TestIDInQuery(t *testing.T) {
	t.Parallel()
	r, err := quirky(t, nil, "query", "querydoor")
	if err != nil {
		t.Fatal(err)
	}
	if got := sums(r.Opened); !slices.Equal(got, []string{"read rita GET /export", "read stan GET /export"}) {
		dump(t, r)
		t.Errorf("opened %v", got)
	}
}

// An answer that repeats the id from the request tells nobody anything new.
func TestEcho(t *testing.T) {
	e := &engine{cfg: &config.Config{Sets: config.Ordered[string]{Map: map[string]string{"private": "alice"}}}}
	const id = "0b6f0c1e-7d0a-4a54-9f0f-1d2c3b4a5968"
	p := &pair{old: &target.Side{}, fresh: &target.Side{}}
	p.secrets[1] = map[string]target.Text{id: {Set: "private", Name: "folder.id"}}
	r := target.Reply{Status: 200, Body: []byte(`{"folder_id":"` + id + `"}`)}
	c := call{}
	if len(e.foreign(p, 1, "rita", c, r)) != 1 {
		t.Error("a foreign id that was not asked for must count")
	}
	c.rec[1].Body = map[string]any{"folder_id": id}
	if got := e.foreign(p, 1, "rita", c, r); len(got) > 0 {
		t.Errorf("an echo counts as shown: %v", got)
	}
}

func TestHeadersOfBothSides(t *testing.T) {
	e := &engine{head: map[string]*lost{}}
	h := func(kv ...string) http.Header {
		out := http.Header{}
		for i := 0; i < len(kv); i += 2 {
			out.Set(kv[i], kv[i+1])
		}
		return out
	}
	e.noteHeaders("a", h("Content-Security-Policy", "connect-src http://127.0.0.1:15001"), h("Content-Security-Policy", "connect-src http://127.0.0.1:15002"))
	if len(e.head) > 0 {
		t.Error("the port of each version counts as a change")
	}
	const o, c = "Access-Control-Allow-Origin", "Access-Control-Allow-Credentials"
	e.noteHeaders("a", h(o, target.Elsewhere), h(o, target.Elsewhere, c, "true"))
	if len(e.head) != 1 {
		t.Error("answers can now be read with the login of the visitor, and nobody says so")
	}
}
