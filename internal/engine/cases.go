package engine

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/Mrutyunjaya98Gouda/stayshut/internal/config"
	"github.com/Mrutyunjaya98Gouda/stayshut/internal/spec"
	"github.com/Mrutyunjaya98Gouda/stayshut/internal/target"
)

// call is one request, prepared for both versions, because the same thing can
// have another id in each.
type call struct {
	path [2]string
	rec  [2]target.Recorded
	with string // whose things it names, such as "project of private"
	set  string // the foreign set it aims at
	id   bool   // names something by its id
	nth  int
}

var (
	params  = regexp.MustCompile(`\{([^}]+)\}`)
	idName  = regexp.MustCompile(`(?i)(_ids?|[a-z]Ids?|[a-z]IDs?)$`)
	idTail  = regexp.MustCompile(`(?i)[_-]?ids?$`)
	freeKey = []string{"title", "name", "description", "comment", "text", "content", "body", "message"}
)

// pool finds things of the sample data by kind and set.
type pool map[[2]string][2]any

func newPool(old, fresh []target.Object) (pool, error) {
	if len(old) != len(fresh) {
		return nil, fmt.Errorf("the sample data differs: %d things in the old version, %d in the new one", len(old), len(fresh))
	}
	p := pool{}
	for i, a := range old {
		b := fresh[i]
		if a.Kind != b.Kind || a.Set != b.Set {
			return nil, fmt.Errorf("the sample data differs: %s in the old version, %s in the new one", a.Kind, b.Kind)
		}
		if k := [2]string{a.Kind, a.Set}; p[k] == [2]any{} {
			p[k] = [2]any{a.ID, b.ID}
		}
	}
	return p, nil
}

// pick finds the thing that a name such as "project", "other_task" or
// "projecttask" stands for.
func (p pool) pick(set string, names ...string) ([2]any, string, bool) {
	for _, n := range names {
		n = target.Singular(n)
		if v, ok := p[[2]string{n, set}]; ok && n != "" {
			return v, n, true
		}
	}
	for _, n := range names {
		n = target.Singular(n)
		best := ""
		for k := range p {
			if k[1] == set && k[0] != "" && strings.HasSuffix(n, k[0]) && (len(k[0]) > len(best) || len(k[0]) == len(best) && k[0] < best) {
				best = k[0]
			}
		}
		if best != "" {
			return p[[2]string{best, set}], best, true
		}
	}
	return [2]any{}, "", false
}

type param struct {
	name  string
	after string // the part of the address before it
	fixed []string
	kinds []string // likely kinds, best first
}

func paramsOf(op spec.Op, c *config.Config) []param {
	var out []param
	prev := ""
	segs := strings.Split(op.Path, "/")
	for i, seg := range segs {
		before := ""
		if i > 0 && seg == params.FindString(seg) {
			before = segs[i-1]
		}
		all := params.FindAllStringSubmatch(seg, -1)
		if all == nil {
			prev = seg
			continue
		}
		for _, m := range all { // several in "{index}.{type}"
			p := param{name: m[1], after: before, kinds: []string{idTail.ReplaceAllString(m[1], ""), prev}}
			prev = ""
			if k, ok := c.Kind(op.Method, op.Path, m[1]); ok {
				if f, ok := strings.CutPrefix(k, "="); ok {
					p.fixed, prev = strings.Split(f, "|"), f
				}
				p.kinds = []string{k}
			}
			out = append(out, p)
		}
	}
	return out
}

// bodyID is a place in a body that names a thing by its id.
type bodyID struct {
	at    []string
	kinds []string
	list  bool
}

func bodyIDs(op spec.Op, body any, c *config.Config, p pool, set string) []bodyID {
	var out []bodyID
	seen := map[string]bool{}
	add := func(at []string, key string, list, sure bool) {
		k := strings.Join(at, ".")
		if seen[k] || key == "" || strings.EqualFold(key, "id") && len(at) < 2 {
			return
		}
		names := []string{idTail.ReplaceAllString(key, "")}
		if strings.EqualFold(key, "id") {
			names = []string{at[len(at)-2]}
		}
		if x, ok := c.Kind(op.Method, op.Path, key); ok {
			if strings.HasPrefix(x, "=") {
				return
			}
			names = []string{x}
		} else if !sure && !idName.MatchString(key) {
			// "project": 5 counts only if there are projects.
			if _, ok := p[[2]string{target.Singular(key), set}]; !ok {
				return
			}
		}
		seen[k] = true
		out = append(out, bodyID{slices.Clone(at), names, list})
	}
	var walk func(v any, at []string)
	walk = func(v any, at []string) {
		o, ok := v.(map[string]any)
		if !ok {
			return
		}
		for _, k := range slices.Sorted(maps.Keys(o)) {
			here := append(slices.Clone(at), k)
			switch x := o[k].(type) {
			case map[string]any:
				walk(x, here)
			case []any:
				if len(x) > 0 {
					if _, nested := x[0].(map[string]any); nested {
						continue
					}
				}
				add(here, k, true, false)
			default:
				add(here, k, false, strings.EqualFold(k, "id") && len(here) > 1)
			}
		}
	}
	walk(body, nil)
	for _, k := range slices.Sorted(maps.Keys(op.Body)) {
		if _, ok := p[[2]string{target.Singular(k), set}]; ok || idName.MatchString(k) {
			add([]string{k}, k, op.Body[k] == "array", false)
		}
	}
	return out
}

func set(v any, at []string, to any) any {
	o, _ := v.(map[string]any)
	c := maps.Clone(o)
	if c == nil {
		c = map[string]any{}
	}
	if len(at) == 1 {
		c[at[0]] = to
	} else {
		c[at[0]] = set(c[at[0]], at[1:], to)
	}
	return c
}

func get(v any, at []string) (any, bool) {
	for _, k := range at {
		o, ok := v.(map[string]any)
		if !ok {
			return nil, false
		}
		if v, ok = o[k]; !ok {
			return nil, false
		}
	}
	return v, true
}

// cases mixes the actor's own things with those of a foreign set in every way
// the operation allows. own is a set of the actor, or empty for nobody. With
// an empty foreign set, only the plain request with the own things is made.
func (e *engine) cases(p *pair, op spec.Op, own, foreign string) (out []call, missing string) {
	ps := paramsOf(op, e.cfg)
	key := op.Method + " " + config.Plain(op.Path)
	basis := cmp.Or(own, foreign)
	var known [2]target.Recorded
	has, mine := false, false
	for i, s := range p.sides() {
		l := s.Known[key]
		if known[i], mine = l[basis]; mine {
			has = true
			continue
		}
		for _, k := range slices.Sorted(maps.Keys(l)) {
			known[i], has = l[k], true
			break
		}
	}
	free := 0
	for _, x := range ps {
		if x.fixed == nil {
			free++
		}
	}
	if free > 6 {
		return nil, "too many parameters"
	}
	seen := map[string]bool{}
	for round := range rounds(ps) << free {
		mask, fixed := (1<<free)-1-round%(1<<free), round>>free
		if foreign == "" && mask != 0 {
			continue
		}
		var c call
		c.path = [2]string{op.Path, op.Path}
		var with []string
		ok, bit := true, 0
		for _, x := range ps {
			var v [2]any
			kind := ""
			if x.fixed != nil {
				one := x.fixed[fixed%len(x.fixed)]
				v, fixed = [2]any{one, one}, fixed/len(x.fixed)
			} else {
				from := own
				if mask>>(free-1-bit)&1 == 1 {
					from = foreign
				}
				bit++
				if from == "" {
					ok = false
					break
				}
				if v, kind, ok = p.pool.pick(from, x.kinds...); !ok {
					missing = x.name
					break
				}
				with = append(with, kind+" of "+from)
			}
			for i := range v {
				c.path[i] = strings.ReplaceAll(c.path[i], "{"+x.name+"}", target.Segment(x.after, v[i]))
			}
		}
		if !ok || seen[c.path[0]] {
			continue
		}
		seen[c.path[0]] = true
		c.with, c.set, c.id, c.rec = strings.Join(with, ", "), foreign, free > 0, known
		var ids []bodyID
		if op.Method != "GET" {
			if !has && len(op.Body) > 0 {
				b := map[string]any{}
				for _, k := range freeKey {
					if op.Body[k] == "string" {
						b[k] = "stayshut"
					}
				}
				c.rec = [2]target.Recorded{{Body: b}, {Body: b}}
			}
			ids = bodyIDs(op, c.rec[0].Body, e.cfg, p.pool, basis)
			// The recorded example names things of whoever made it.
			for _, f := range ids {
				v, there := get(c.rec[0].Body, f.at)
				if mine || !there || v == nil || slices.Contains([]string{"0", ""}, fmt.Sprint(v)) {
					continue
				}
				if v, _, ok := p.pool.pick(basis, f.kinds...); ok {
					c.rec = f.put(c.rec, v)
				}
			}
		} else {
			for i := range known {
				c.rec[i] = target.Recorded{Query: known[i].Query}
			}
		}
		for i := range c.path {
			c.path[i] = target.Join(c.path[i], c.rec[i].Query)
		}
		asked := e.asks(p.pool, op, foreign, own)
		if mask != 0 || free == 0 || foreign == "" {
			out = append(out, c)
			if op.Method == "GET" {
				for _, q := range e.queries(op) {
					d := c
					for i := range d.path {
						d.path[i] = target.Join(d.path[i], q)
					}
					out = append(out, d)
				}
			}
		}
		if mask == 0 || free == 0 || own == "" { // whose things the query names
			for _, a := range asked {
				d := c
				for i := range d.path {
					d.path[i] = target.Join(d.path[i], a.query[i])
				}
				d.id = true
				d.with = strings.TrimPrefix(c.with+", "+a.with, ", ")
				out = append(out, d)
			}
		}
		if mask == 0 && op.Method != "GET" && foreign != "" && own != "" {
			for _, f := range ids {
				v, kind, ok := p.pool.pick(foreign, f.kinds...)
				if mine, _, _ := p.pool.pick(own, f.kinds...); !ok || v == mine {
					continue
				}
				d := c
				d.rec = f.put(d.rec, v)
				d.id = true
				d.with = strings.TrimPrefix(c.with+", "+strings.Join(f.at, ".")+" is the "+kind+" of "+foreign, ", ")
				out = append(out, d)
			}
		}
	}
	return out, missing
}

type asked struct {
	query [2]string
	with  string
}

// asks lists the ways to name a foreign thing in the query, as in
// /export?note_id=5. Without a foreign set, it names the own things.
func (e *engine) asks(p pool, op spec.Op, foreign, own string) []asked {
	var out []asked
	var all [2]url.Values
	n := 0
	for _, q := range op.Asks {
		kinds := []string{idTail.ReplaceAllString(q, "")}
		if strings.EqualFold(q, "id") {
			kinds = []string{target.KindOf(op.Path)}
		}
		if x, ok := e.cfg.Kind(op.Method, op.Path, q); ok {
			if strings.HasPrefix(x, "=") {
				continue
			}
			kinds = []string{x}
		} else if !idName.MatchString(q) && !strings.EqualFold(q, "id") {
			if _, ok := p[[2]string{target.Singular(q), cmp.Or(foreign, own)}]; !ok {
				continue
			}
		}
		v, kind, ok := p.pick(cmp.Or(foreign, own), kinds...)
		if !ok || op.Method != "GET" && !strings.HasSuffix(op.Path, "}") && kind == target.KindOf(op.Path) {
			continue // POST /notes?note_id=5 chooses the id of a new note
		}
		n++
		a := asked{with: q + " is the " + kind + " of " + cmp.Or(foreign, own)}
		for i := range v {
			if all[i] == nil {
				all[i] = url.Values{}
			}
			all[i].Set(q, fmt.Sprint(v[i]))
			a.query[i] = url.Values{q: {fmt.Sprint(v[i])}}.Encode()
		}
		out = append(out, a)
	}
	if n > 1 { // some want them all
		out = append(out, asked{[2]string{all[0].Encode(), all[1].Encode()}, "all ids in the query are of " + cmp.Or(foreign, own)})
	}
	return out
}

// rounds counts the combinations of fixed values.
func rounds(ps []param) int {
	n := 1
	for _, p := range ps {
		n *= max(1, len(p.fixed))
	}
	return n
}

// queries lists the ways to ask that the API description or the person names.
func (e *engine) queries(op spec.Op) []string {
	var out []string
	for _, q := range slices.Sorted(maps.Keys(op.Query)) {
		for _, v := range op.Query[q] {
			out = append(out, url.Values{q: {v}}.Encode())
		}
	}
	for _, x := range e.cfg.Queries {
		if at, q, _ := strings.Cut(x, "?"); config.Match(at, op.Method, op.Path) {
			out = append(out, q)
		}
	}
	return out
}

func (f bodyID) put(r [2]target.Recorded, v [2]any) [2]target.Recorded {
	for i := range r {
		x := v[i]
		if f.list {
			x = []any{x}
		}
		r[i].Body = set(r[i].Body, f.at, x)
	}
	return r
}

// whole is the text of a request, without its address.
func whole(r target.Recorded) string {
	b, _ := json.Marshal([]any{r.Body, r.Form, r.Upload}) // came from YAML and JSON, so it can be written
	return string(b)
}

func short(r target.Recorded) string {
	if r.Body == nil {
		return ""
	}
	b, _ := json.Marshal(r.Body)
	return cut(string(b), 400)
}
