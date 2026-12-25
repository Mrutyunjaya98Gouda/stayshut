// Package demo is a small notes server with doors that can be opened on
// purpose. The demo command and the tests use it as the program under test.
package demo

import (
	"cmp"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Config is the StayShut configuration for this server.
//
//go:embed stayshut.yaml
var Config []byte

// Flaws are the doors that can be opened, with what they do.
var Flaws = map[string]string{
	"anonymous":   "a note is shown without a login",
	"list":        "the list shows the notes of everybody",
	"parent":      "a comment is looked up without checking which note it belongs to",
	"move":        "a note can be put into a folder of somebody else",
	"delete":      "everybody can delete a note",
	"key":         "invited readers see the key for the public link",
	"rename":      "changing a comment also renames the folder that the body names",
	"header":      "the header X-Content-Type-Options is gone",
	"cookie":      "the login cookie loses HttpOnly",
	"origin":      "any website may read the answers",
	"unvalidated": "the check for the folder comes after the check of the title",
}

// Expire is no door: logins end after half a second. A comparison would then
// see nothing but refusals.
const Expire = "expire"

type note struct {
	ID      int       `json:"id"`
	Owner   string    `json:"owner"`
	Title   string    `json:"title"`
	Folder  int       `json:"folder_id"`
	Key     string    `json:"key,omitempty"`
	Readers []string  `json:"readers,omitempty"`
	Changed time.Time `json:"changed"`
}

type state struct {
	Users    map[string]string // name to password
	Tokens   map[string]string // token to name
	Notes    map[int]*note
	Comments map[int]map[int]string // note, comment
	Folders  map[int][2]string      // owner, name
	Next     int
	Began    time.Time // the last login
}

type server struct {
	mu    sync.Mutex
	file  string
	flaws map[string]bool
	state
}

// New makes the server. It keeps its data in dir.
func New(dir string, flaws []string) (http.Handler, error) {
	s := &server{file: filepath.Join(dir, "notes.json"), flaws: map[string]bool{}}
	for _, f := range flaws {
		if _, ok := Flaws[f]; !ok && f != "" && f != Expire {
			return nil, fmt.Errorf("unknown flaw %q, there are: %s", f, strings.Join(slices.Sorted(maps.Keys(Flaws)), ", "))
		}
		s.flaws[f] = true
	}
	s.state = state{Users: map[string]string{}, Tokens: map[string]string{}, Notes: map[int]*note{}, Comments: map[int]map[int]string{}, Folders: map[int][2]string{}}
	if b, err := os.ReadFile(s.file); err == nil {
		if err := json.Unmarshal(b, &s.state); err != nil {
			return nil, err
		}
	}
	m := http.NewServeMux()
	m.HandleFunc("GET /openapi.json", func(w http.ResponseWriter, _ *http.Request) { _ = json.NewEncoder(w).Encode(api()) })
	for pattern, f := range s.routes() {
		m.HandleFunc(pattern, s.handle(f))
	}
	return m, nil
}

type request struct {
	who        string
	id, second int
	in         struct {
		Name, Password, Title, Text, Reader string
		Folder                              int `json:"folder_id"`
	}
	w http.ResponseWriter
}

type fault struct {
	status int
	text   string
}

func (f fault) Error() string { return f.text }

var (
	missing = fault{404, "not found"}
	denied  = fault{403, "not yours"}
	login   = fault{401, "log in first"}
)

func (s *server) handle(f func(*request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		q := &request{w: w, who: s.Tokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]}
		if c, err := r.Cookie("session"); err == nil && q.who == "" {
			q.who = s.Tokens[c.Value]
		}
		if s.flaws[Expire] && time.Since(s.Began) > 500*time.Millisecond {
			q.who = ""
		}
		q.id, _ = strconv.Atoi(r.PathValue("id"))
		q.second, _ = strconv.Atoi(r.PathValue("second"))
		w.Header().Set("Content-Type", "application/json")
		if !s.flaws["header"] {
			w.Header().Set("X-Content-Type-Options", "nosniff")
		}
		if s.flaws["origin"] {
			w.Header().Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
		}
		var out any
		err := error(nil)
		if r.Method != "GET" && r.ContentLength > 0 {
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&q.in) != nil {
				err = fault{400, "no valid JSON"}
			}
		}
		if err == nil {
			out, err = f(q)
		}
		if err == nil && r.Method != "GET" {
			var b []byte
			if b, err = json.Marshal(s.state); err == nil {
				err = os.WriteFile(s.file, b, 0o600)
			}
		}
		if err != nil {
			status := 500
			if x, ok := err.(fault); ok { //nolint:errorlint // never wrapped
				status = x.status
			}
			w.WriteHeader(status)
			out = map[string]string{"error": err.Error()}
		}
		_ = json.NewEncoder(w).Encode(out)
	}
}

func (s *server) next() int { s.Next++; return s.Next }

// note finds one that the person may read, or, with own, may change.
func (s *server) note(q *request, own bool) (*note, error) {
	n := s.Notes[q.id]
	switch {
	case q.who == "" && !s.flaws["anonymous"], q.who == "" && own:
		return nil, login
	case n == nil:
		return nil, missing
	case n.Owner == q.who, !own && s.flaws["anonymous"]:
		return n, nil
	case slices.Contains(n.Readers, q.who):
		if own {
			return nil, denied
		}
		return n, nil
	}
	return nil, missing
}

func (s *server) show(q *request, n *note) note {
	c := *n
	if c.Owner != q.who {
		c.Readers = nil
		if !s.flaws["key"] {
			c.Key = ""
		}
	}
	return c
}

func (s *server) folder(q *request, id int) error {
	if f, ok := s.Folders[id]; id != 0 && (!ok || f[0] != q.who) {
		return missing
	}
	return nil
}

func (s *server) routes() map[string]func(*request) (any, error) {
	return map[string]func(*request) (any, error){
		"POST /register": func(q *request) (any, error) {
			if q.in.Name == "" || s.Users[q.in.Name] != "" {
				return nil, fault{400, "choose another name"}
			}
			s.Users[q.in.Name] = q.in.Password
			return map[string]string{"name": q.in.Name}, nil
		},
		"POST /login": func(q *request) (any, error) {
			if p := s.Users[q.in.Name]; p == "" || p != q.in.Password {
				return nil, fault{401, "wrong name or password"}
			}
			t := rand.Text()
			s.Tokens[t], s.Began = q.in.Name, time.Now()
			http.SetCookie(q.w, &http.Cookie{Name: "session", Value: t, HttpOnly: !s.flaws["cookie"], SameSite: http.SameSiteLaxMode}) //nolint:gosec // a demo
			return map[string]string{"token": t}, nil
		},
		"GET /notes": func(q *request) (any, error) {
			if q.who == "" {
				return nil, login
			}
			out := []note{}
			for _, id := range slices.Sorted(maps.Keys(s.Notes)) {
				if n := s.Notes[id]; n.Owner == q.who || slices.Contains(n.Readers, q.who) || s.flaws["list"] {
					out = append(out, s.show(q, n))
				}
			}
			return out, nil
		},
		"POST /notes": func(q *request) (any, error) {
			if q.who == "" {
				return nil, login
			}
			if err := s.folder(q, q.in.Folder); err != nil {
				return nil, err
			}
			n := &note{ID: s.next(), Owner: q.who, Title: q.in.Title, Folder: q.in.Folder, Key: rand.Text(), Changed: time.Now()}
			s.Notes[n.ID] = n
			return s.show(q, n), nil
		},
		"GET /notes/{id}": func(q *request) (any, error) {
			n, err := s.note(q, false)
			if err != nil {
				return nil, err
			}
			return s.show(q, n), nil
		},
		"PUT /notes/{id}": func(q *request) (any, error) {
			n, err := s.note(q, true)
			if err != nil {
				return nil, err
			}
			if s.flaws["unvalidated"] && q.in.Title == "" {
				return nil, fault{400, "the title is empty"}
			}
			if !s.flaws["move"] {
				if err := s.folder(q, q.in.Folder); err != nil {
					return nil, err
				}
			}
			n.Title, n.Folder, n.Changed = cmp.Or(q.in.Title, n.Title), q.in.Folder, time.Now()
			return s.show(q, n), nil
		},
		"DELETE /notes/{id}": func(q *request) (any, error) {
			if _, err := s.note(q, true); err != nil && (!s.flaws["delete"] || q.who == "") {
				return nil, err
			}
			delete(s.Notes, q.id)
			delete(s.Comments, q.id)
			return map[string]string{}, nil
		},
		"POST /notes/{id}/readers": func(q *request) (any, error) {
			n, err := s.note(q, true)
			if err != nil {
				return nil, err
			}
			n.Readers = append(n.Readers, q.in.Reader)
			return map[string]string{}, nil
		},
		"POST /notes/{id}/comments": func(q *request) (any, error) {
			if _, err := s.note(q, false); err != nil || q.who == "" {
				if err == nil {
					err = login
				}
				return nil, err
			}
			if s.Comments[q.id] == nil {
				s.Comments[q.id] = map[int]string{}
			}
			id := s.next()
			s.Comments[q.id][id] = q.in.Text
			return map[string]any{"id": id, "text": q.in.Text}, nil
		},
		"GET /notes/{id}/comments/{second}": func(q *request) (any, error) {
			if _, err := s.note(q, false); err != nil {
				return nil, err
			}
			t, ok := s.Comments[q.id][q.second]
			if s.flaws["parent"] {
				for _, l := range s.Comments {
					if x, there := l[q.second]; there {
						t, ok = x, true
					}
				}
			}
			if !ok {
				return nil, missing
			}
			return map[string]any{"id": q.second, "text": t}, nil
		},
		"PUT /notes/{id}/comments/{second}": func(q *request) (any, error) {
			if _, err := s.note(q, true); err != nil {
				return nil, err
			}
			if _, ok := s.Comments[q.id][q.second]; !ok {
				return nil, missing
			}
			s.Comments[q.id][q.second] = q.in.Text
			if f, ok := s.Folders[q.in.Folder]; ok && s.flaws["rename"] {
				s.Folders[q.in.Folder] = [2]string{f[0], q.in.Text}
			}
			return map[string]any{"id": q.second, "text": q.in.Text}, nil
		},
		"POST /folders": func(q *request) (any, error) {
			if q.who == "" {
				return nil, login
			}
			id := s.next()
			s.Folders[id] = [2]string{q.who, q.in.Name}
			return map[string]any{"id": id, "name": q.in.Name}, nil
		},
		"GET /folders/{id}": func(q *request) (any, error) {
			if q.who == "" {
				return nil, login
			}
			if err := s.folder(q, q.id); err != nil {
				return nil, err
			}
			return map[string]any{"id": q.id, "name": s.Folders[q.id][1]}, nil
		},
	}
}

func api() map[string]any {
	type m = map[string]any
	paths := m{}
	add := func(method, path string, fields ...string) {
		op := m{"responses": m{"200": m{"description": "done"}}}
		if len(fields) > 0 {
			p := m{}
			for _, f := range fields {
				t := "string"
				if strings.HasSuffix(f, "_id") {
					t = "integer"
				}
				p[f] = m{"type": t}
			}
			op["requestBody"] = m{"content": m{"application/json": m{"schema": m{"type": "object", "properties": p}}}}
		}
		o, _ := paths[path].(m)
		if o == nil {
			o = m{}
			paths[path] = o
		}
		o[method] = op
	}
	add("post", "/register", "name", "password")
	add("post", "/login", "name", "password")
	add("get", "/notes")
	add("post", "/notes", "title", "folder_id")
	add("get", "/notes/{note}")
	add("put", "/notes/{note}", "title", "folder_id")
	add("delete", "/notes/{note}")
	add("post", "/notes/{note}/readers", "reader")
	add("post", "/notes/{note}/comments", "text")
	add("get", "/notes/{note}/comments/{comment}")
	add("put", "/notes/{note}/comments/{comment}", "text", "folder_id")
	add("post", "/folders", "name")
	add("get", "/folders/{folder}")
	return m{"openapi": "3.0.3", "info": m{"title": "Notes", "version": "1"}, "paths": paths}
}

// Serve runs the server until the context ends.
func Serve(ctx context.Context, port, dir string, flaws []string) error {
	h, err := New(dir, flaws)
	if err != nil {
		return err
	}
	s := &http.Server{Addr: "127.0.0.1:" + port, Handler: h, ReadHeaderTimeout: 5 * time.Second}
	defer context.AfterFunc(ctx, func() { _ = s.Close() })()
	return s.ListenAndServe()
}
