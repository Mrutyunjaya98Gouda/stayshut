package target

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Mrutyunjaya98Gouda/stayshut/internal/config"
	"github.com/Mrutyunjaya98Gouda/stayshut/internal/spec"
)

// Object is one thing of the sample data, such as the note of a person.
type Object struct {
	Kind, Set string
	ID        any // json.Number or string
}

// Text says where a planted text or a random value of the sample data is from.
type Text struct{ Set, Name string }

// Recorded is a request of the sample data. Its body is a working example for
// the operation.
type Recorded struct {
	Query  string // what the operation wants after the question mark
	Body   any
	Form   url.Values
	Upload map[string]string
}

// Reply is what the program answered.
type Reply struct {
	Status int
	Header http.Header
	Body   []byte
}

// OK is true for an accepted request.
func (r Reply) OK() bool { return r.Status >= 200 && r.Status < 300 }

// Side is one version with its sample data.
type Side struct {
	Name    string
	Spec    *spec.Spec
	Objects []Object
	Known   map[string]map[string]Recorded // "PUT /notes/{}" and set to a working body
	Secrets map[string]Text                // random value in an answer; without a set if several have it
	Texts   map[string]Text                // planted text
	Logins  map[string]Reply               // answers to the logins

	cfg     *config.Config
	proc    *Process
	base    string
	headers map[string]http.Header
	client  *http.Client
	texts   map[string]int
	times   map[string]int // how often a set used an operation for its sample data
}

// Elsewhere is the website that every reading request claims to come from.
const Elsewhere = "https://stayshut.invalid"

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

const maxAnswer = 16 << 20

// Marker finds the texts that StayShut planted. They name the owner's set.
var Marker = regexp.MustCompile(`(?i)ss([a-z]{2,20})\d{3,}x`)

// New starts a version, creates the sample data and saves that state.
func New(ctx context.Context, c *config.Config, which, dir string) (*Side, error) {
	prog := c.Old
	if which == "new" {
		prog = c.New
	}
	p, err := newProcess(c, prog, dir)
	if err != nil {
		return nil, err
	}
	s := &Side{Name: which, cfg: c, proc: p, Known: map[string]map[string]Recorded{}, Secrets: map[string]Text{}, Texts: map[string]Text{}, Logins: map[string]Reply{}, headers: map[string]http.Header{}, texts: map[string]int{}, times: map[string]int{},
		client: &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 8, DialContext: p.dial}, Timeout: 30 * time.Second, CheckRedirect: noRedirect}}
	if err := s.prepare(ctx); err != nil {
		return nil, fmt.Errorf("%s version: %w", which, errors.Join(err, s.Close()))
	}
	return s, nil
}

// Close ends the program.
func (s *Side) Close() error {
	s.client.CloseIdleConnections()
	return s.proc.stop(context.Background(), true)
}

// Reset puts back the state right after the sample data was created.
func (s *Side) Reset(ctx context.Context) error {
	s.client.CloseIdleConnections()
	if err := s.proc.restore(ctx); err != nil {
		return fmt.Errorf("%s version: %w", s.Name, err)
	}
	return nil
}

func (s *Side) prepare(ctx context.Context) error {
	if err := s.proc.start(ctx, startTimeout); err != nil {
		return err
	}
	if err := s.readSpec(ctx); err != nil {
		return err
	}
	for _, k := range s.cfg.People.Keys {
		if err := s.login(ctx, k); err != nil {
			return fmt.Errorf("people: %s: %w", k, err)
		}
	}
	for _, set := range s.cfg.Sets.Keys {
		for _, st := range s.cfg.Samples {
			who := cmp.Or(st.As, s.cfg.Sets.Map[set])
			if err := s.step(ctx, st, who, set); err != nil {
				return fmt.Errorf("samples for %s: %w", set, err)
			}
		}
	}
	for _, st := range s.cfg.Links {
		if err := s.step(ctx, st, st.As, ""); err != nil {
			return fmt.Errorf("links: %w", err)
		}
	}
	for _, set := range s.cfg.Sets.Keys {
		for _, st := range s.cfg.Examples {
			who := cmp.Or(st.As, s.cfg.Sets.Map[set])
			m, path, err := st.Request()
			if err != nil {
				return err
			}
			path, _, _ = strings.Cut(path, "?")
			rec, err := s.record(st, who, set)
			if err != nil {
				return fmt.Errorf("examples for %s: %s: %w", set, st.Do, err)
			}
			s.name(rec, KindOf(path))
			s.know(m+" "+config.Plain(s.Spec.Find(m, path)), set, rec, true)
		}
	}
	return s.proc.save(ctx)
}

func (s *Side) know(key, set string, rec Recorded, replace bool) {
	if s.Known[key] == nil {
		s.Known[key] = map[string]Recorded{}
	}
	if _, ok := s.Known[key][set]; !ok || replace {
		s.Known[key][set] = rec
	}
}

func (s *Side) readSpec(ctx context.Context) error {
	var b []byte
	if file := filepath.Join(s.cfg.Dir, s.cfg.API); !strings.HasPrefix(s.cfg.API, "/") {
		x, err := os.ReadFile(strings.ReplaceAll(file, "{side}", s.Name)) //nolint:gosec // named by the person
		if err != nil {
			return err
		}
		b = x
	} else {
		r, err := s.send(ctx, "GET", s.cfg.API, nil, "", nil)
		if err != nil {
			return err
		}
		if !r.OK() {
			return fmt.Errorf("the API description %s answered %d", s.cfg.API, r.Status)
		}
		b = r.Body
	}
	sp, err := spec.Parse(b)
	if err != nil {
		return err
	}
	s.Spec, s.base = sp, sp.Base
	if s.cfg.Base != "" {
		s.base = strings.TrimRight(s.cfg.Base, "/")
	}
	return nil
}

func (s *Side) login(ctx context.Context, who string) error {
	p := s.cfg.People.Map[who]
	h := http.Header{}
	for k, v := range p.Headers {
		h.Set(k, v)
	}
	if p.Basic != "" {
		h.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(who+":"+p.Basic)))
	}
	s.headers[who] = h
	if p.Signup != nil {
		if _, _, err := s.do(ctx, *p.Signup, cmp.Or(p.Signup.As, config.Nobody), who, false); err != nil {
			return err
		}
	}
	if p.Login == nil {
		return nil
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return err
	}
	if p.Cookies {
		s.client.Jar = jar
		defer func() { s.client.Jar = nil }()
	}
	r, v, err := s.do(ctx, *p.Login, who, who, false)
	if err != nil {
		return err
	}
	s.Logins[who] = r
	if p.Cookies {
		var c []string
		for _, x := range jar.Cookies(&url.URL{Scheme: "http", Host: s.host(), Path: s.base + "/"}) {
			c = append(c, x.Name+"="+x.Value)
		}
		// A Secure cookie is not sent over http, but this address never leaves the machine.
		for _, x := range (&http.Response{Header: r.Header}).Cookies() {
			if kv := x.Name + "=" + x.Value; x.Value != "" && !slices.Contains(c, kv) {
				c = append(c, kv)
			}
		}
		if len(c) == 0 {
			return errors.New("the login set no cookie")
		}
		h.Set("Cookie", strings.Join(c, "; "))
	}
	if p.Token != "" {
		t, ok := Pick(v, p.Token)
		if !ok {
			return fmt.Errorf("no %q in the answer to the login", p.Token)
		}
		line := p.Header
		if line == "" {
			line = "Authorization: Bearer {token}"
		}
		k, x, ok := strings.Cut(line, ":")
		if !ok {
			return fmt.Errorf("header %q must look like: Authorization: Bearer {token}", line)
		}
		h.Set(strings.TrimSpace(k), strings.ReplaceAll(strings.TrimSpace(x), "{token}", fmt.Sprint(t)))
	}
	return nil
}

func (s *Side) step(ctx context.Context, st config.Step, who, set string) error {
	_, v, err := s.do(ctx, st, who, set, true)
	if err != nil {
		return err
	}
	if set == "" || st.Save == "" && st.ID == "" && strings.HasPrefix(st.Do, "GET") {
		return nil
	}
	_, path, _ := st.Request()
	path, _, _ = strings.Cut(path, "?")
	k, at := st.Save, st.ID
	if k == "" {
		k = KindOf(path)
	}
	if at == "" {
		at = "id"
	}
	id, ok := Pick(v, at)
	if !ok {
		if st.Save != "" || st.ID != "" {
			return fmt.Errorf("%s: no %q in the answer", st.Do, at)
		}
		return nil
	}
	switch id.(type) {
	case json.Number, string:
	default:
		return fmt.Errorf("%s: %q is not a number or text", st.Do, at)
	}
	s.Objects = append(s.Objects, Object{Kind: k, Set: set, ID: id})
	return nil
}

// do sends one request of the sample data, and tries again for a while if the
// program is busy. sample is false for sign-ups and logins.
func (s *Side) do(ctx context.Context, st config.Step, who, set string, sample bool) (Reply, any, error) {
	m, path, err := st.Request()
	if err != nil {
		return Reply{}, nil, err
	}
	name := who
	if !sample {
		name = set // whose sign-up or login this is
	}
	path, _, _ = strings.Cut(path, "?")
	filled, err := s.fillPath(path, name, set)
	if err != nil {
		return Reply{}, nil, fmt.Errorf("%s: %w", st.Do, err)
	}
	rec, err := s.record(st, name, set)
	if err != nil {
		return Reply{}, nil, fmt.Errorf("%s: %w", st.Do, err)
	}
	s.name(rec, KindOf(path))
	var r Reply
	var v any
	for i := range 12 {
		if r, err = s.Call(ctx, who, m, Join(filled, rec.Query), rec); err != nil {
			return r, nil, err
		}
		v = Decode(r.Body)
		_, there := Pick(v, st.ID)
		if r.Status < 500 && (there || st.ID == "" || !r.OK()) {
			break
		}
		time.Sleep(time.Duration(i+1) * 40 * time.Millisecond)
	}
	if !r.OK() && (r.Status < 300 || r.Status > 399) {
		return r, nil, fmt.Errorf("%s as %s answered %d: %s", st.Do, who, r.Status, clip(r.Body, 300))
	}
	if sample {
		key := m + " " + config.Plain(s.Spec.Find(m, path))
		s.know(key, set, rec, false)
		s.times[set+" "+key]++
		nth := ""
		if n := s.times[set+" "+key]; n > 1 {
			nth = fmt.Sprintf(" (%d)", n)
		}
		Leaves(v, func(p string, x any) {
			whole, _ := x.(string)
			for _, t := range random.FindAllString(whole, -1) { // also inside of an address or "notes/KEY"
				if Marker.MatchString(t) {
					continue
				}
				if old, ok := s.Secrets[t]; ok && old.Set != set {
					s.Secrets[t] = Text{Name: old.Name} // tells nobody apart
				} else if !ok {
					s.Secrets[t] = Text{set, key + " " + p + nth}
				}
			}
		})
	}
	return r, v, nil
}

// record fills in the body of a step.
func (s *Side) record(st config.Step, who, set string) (Recorded, error) {
	rec := Recorded{}
	_, path, err := st.Request()
	if err != nil {
		return rec, err
	}
	if _, q, ok := strings.Cut(path, "?"); ok {
		x, err := s.fill(q, who, set)
		if err != nil {
			return rec, err
		}
		rec.Query = fmt.Sprint(x)
	}
	if rec.Body, err = s.fillAny(st.Body, who, set); err != nil {
		return rec, err
	}
	for k, v := range st.Form {
		x, err := s.fill(v, who, set)
		if err != nil {
			return rec, err
		}
		if rec.Form == nil {
			rec.Form = url.Values{}
		}
		rec.Form.Set(k, fmt.Sprint(x))
	}
	for _, k := range slices.Sorted(maps.Keys(st.Upload)) {
		x, err := s.fill(st.Upload[k], who, set)
		if err != nil {
			return rec, err
		}
		if rec.Upload == nil {
			rec.Upload = map[string]string{}
		}
		rec.Upload[k] = fmt.Sprint(x)
	}
	return rec, nil
}

// name notes where every planted text of a request went.
func (s *Side) name(rec Recorded, kind string) {
	note := func(p string, v any) {
		for _, m := range Marker.FindAllStringSubmatch(fmt.Sprint(v), -1) {
			if _, ok := s.Texts[m[0]]; !ok {
				s.Texts[m[0]] = Text{m[1], kind + p}
			}
		}
	}
	Leaves(rec.Body, note)
	for k := range rec.Form {
		note("."+k, rec.Form.Get(k))
	}
	for k, v := range rec.Upload {
		note("."+k, v)
	}
}

var (
	random = regexp.MustCompile(`[A-Za-z0-9_\-]{16,}`)
	hole   = regexp.MustCompile(`\{[a-z_.]+\}|\$text|\$email`)
)

// fill replaces {name} (who does it), $text, $email, {note}, {private.note}
// and {private.text}.
func (s *Side) fill(t, who, set string) (any, error) {
	var bad error
	one := func(h string) any {
		k, from := strings.Trim(h, "${}"), set
		if a, b, ok := strings.Cut(k, "."); ok {
			from, k = a, b
		}
		if h == "{name}" {
			return who
		}
		if h[0] == '$' || k == "text" {
			if from == "" {
				bad = errors.New("$text belongs to nobody in links; write {private.text} with the name of a set")
				return ""
			}
			s.texts[from]++
			x := fmt.Sprintf("ss%s%03dx", from, s.texts[from])
			if k == "email" {
				x += "@example.invalid"
			}
			return x
		}
		for _, o := range s.Objects {
			if o.Kind == k && o.Set == from {
				return o.ID
			}
		}
		bad = fmt.Errorf("%s is not known yet", h)
		return ""
	}
	if hole.FindString(t) == t && t != "" {
		return one(t), bad
	}
	return hole.ReplaceAllStringFunc(t, func(h string) string { return fmt.Sprint(one(h)) }), bad
}

// Join puts a query behind an address that may have one already.
func Join(path, query string) string {
	switch {
	case query == "":
		return path
	case strings.Contains(path, "?"):
		return path + "&" + query
	}
	return path + "?" + query
}

// Segment is how an id looks in an address behind another part. Some programs
// call a thing "notes/5" everywhere, but its address is /notes/5.
func Segment(before string, id any) string {
	x := fmt.Sprint(id)
	if i := strings.LastIndex(x, "/"); i > 0 && (x[:i] == before || strings.HasSuffix(x[:i], "/"+before)) {
		x = x[i+1:]
	}
	return url.PathEscape(x)
}

// fillPath is fill for an address.
func (s *Side) fillPath(path, who, set string) (string, error) {
	parts := strings.Split(path, "/")
	for i, x := range parts {
		v, err := s.fill(x, who, set)
		if err != nil {
			return "", err
		}
		parts[i] = fmt.Sprint(v)
		if i > 0 && hole.FindString(x) == x && x != "" {
			parts[i] = Segment(parts[i-1], v)
		}
	}
	return strings.Join(parts, "/"), nil
}

func (s *Side) fillAny(v any, who, set string) (any, error) {
	switch x := v.(type) {
	case string:
		return s.fill(x, who, set)
	case map[string]any:
		out := make(map[string]any, len(x))
		for _, k := range slices.Sorted(maps.Keys(x)) {
			y, err := s.fillAny(x[k], who, set)
			if err != nil {
				return nil, err
			}
			out[k] = y
		}
		return out, nil
	case []any:
		out := make([]any, len(x))
		for i := range x {
			y, err := s.fillAny(x[i], who, set)
			if err != nil {
				return nil, err
			}
			out[i] = y
		}
		return out, nil
	}
	return v, nil
}

func (s *Side) host() string { return "127.0.0.1:" + strconv.Itoa(s.proc.port) }

// Call sends a request as a person. It never follows a redirect.
func (s *Side) Call(ctx context.Context, who, method, path string, rec Recorded) (Reply, error) {
	var body []byte
	ct := ""
	switch {
	case rec.Upload != nil:
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		for _, k := range slices.Sorted(maps.Keys(rec.Upload)) {
			name, data := "sample.txt", []byte(rec.Upload[k])
			if rec.Upload[k] == "png" {
				name, data = "sample.png", png
			}
			f, err := w.CreateFormFile(k, name)
			if err != nil {
				return Reply{}, err
			}
			if _, err := f.Write(data); err != nil {
				return Reply{}, err
			}
		}
		for k := range rec.Form {
			if err := w.WriteField(k, rec.Form.Get(k)); err != nil {
				return Reply{}, err
			}
		}
		if err := w.Close(); err != nil {
			return Reply{}, err
		}
		body, ct = b.Bytes(), w.FormDataContentType()
	case rec.Form != nil:
		body, ct = []byte(rec.Form.Encode()), "application/x-www-form-urlencoded"
	case rec.Body != nil:
		b, err := json.Marshal(rec.Body)
		if err != nil {
			return Reply{}, err
		}
		body, ct = b, "application/json"
	}
	r, err := s.send(ctx, method, s.base+path, body, ct, s.headers[who])
	if err == nil && r.Status == http.StatusTooManyRequests {
		err = fmt.Errorf("%s version: %s %s answered 429, too many requests. A limit makes everything look refused. Switch it off in the settings of the program, or name the operation under skip", s.Name, method, path)
	}
	return r, err
}

func (s *Side) send(ctx context.Context, method, path string, body []byte, ct string, h http.Header) (Reply, error) {
	for try := 0; ; try++ {
		q, err := http.NewRequestWithContext(ctx, method, "http://"+s.host()+path, bytes.NewReader(body))
		if err != nil {
			return Reply{}, err
		}
		if q.URL.Host != s.host() || q.URL.User != nil { // "@example.org/x" as the base would lead there
			return Reply{}, fmt.Errorf("%q is not an address on this computer", s.host()+path)
		}
		maps.Copy(q.Header, h)
		if method == http.MethodGet { // a website that no program should trust
			q.Header.Set("Origin", Elsewhere)
		}
		if ct != "" {
			q.Header.Set("Content-Type", ct)
		}
		r, err := s.client.Do(q)
		if err != nil {
			if try < 2 && ctx.Err() == nil {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			return Reply{}, s.unanswered(method, path, err)
		}
		b, err := io.ReadAll(io.LimitReader(r.Body, maxAnswer+1))
		_ = r.Body.Close()
		if len(b) > maxAnswer { // foreign data in the rest would go unnoticed
			err = fmt.Errorf("it is longer than %d MiB", maxAnswer>>20)
		}
		if err != nil {
			return Reply{}, s.unanswered(method, path, err)
		}
		if r.StatusCode >= 500 && try < 2 { // often only "database is locked"
			time.Sleep(time.Duration(try+1) * 50 * time.Millisecond)
			continue
		}
		return Reply{r.StatusCode, r.Header, b}, nil
	}
}

func (s *Side) unanswered(method, path string, err error) error {
	return fmt.Errorf("%s version did not finish its answer to %s %s: %w; if that is normal there, as for a stream of events, name the operation under skip", s.Name, method, path, err)
}

func clip(b []byte, n int) string {
	return strings.TrimSpace(string(b[:min(n, len(b))]))
}
