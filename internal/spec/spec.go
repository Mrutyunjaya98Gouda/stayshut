// Package spec reads an OpenAPI 3 or Swagger 2 description: which operations a
// program has, and which fields their bodies take.
package spec

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Op is one operation, for example PUT /notes/{id}.
type Op struct {
	Method, Path string
	Body         map[string]string   // field name to JSON type
	Query        map[string][]string // query parameters with a fixed list of values
	Asks         []string            // names of the other query parameters
}

// Spec is a whole description.
type Spec struct {
	Base string
	Ops  []Op
}

type object = map[string]any

const maxDepth = 12

// Parse reads JSON or YAML.
func Parse(b []byte) (*Spec, error) {
	var doc object
	if err := json.Unmarshal(b, &doc); err != nil {
		if err := yaml.Unmarshal(b, &doc); err != nil {
			return nil, errors.New("the API description is neither JSON nor YAML")
		}
	}
	paths := obj(doc["paths"])
	if len(paths) == 0 {
		return nil, errors.New("the API description names no addresses (paths)")
	}
	s := &Spec{}
	if v, ok := doc["basePath"].(string); ok {
		s.Base = v
	} else if l, ok := doc["servers"].([]any); ok && len(l) > 0 {
		if u, err := url.Parse(fmt.Sprint(obj(l[0])["url"])); err == nil {
			s.Base = u.Path
		}
	}
	if s.Base = strings.Trim(s.Base, "/"); s.Base != "" {
		s.Base = "/" + s.Base
	}
	for _, p := range slices.Sorted(maps.Keys(paths)) {
		item := obj(resolve(doc, paths[p], 0))
		for _, m := range []string{"get", "post", "put", "patch", "delete"} {
			o := obj(item[m])
			if o == nil {
				continue
			}
			op := Op{Method: strings.ToUpper(m), Path: p, Body: map[string]string{}, Query: map[string][]string{}}
			shared, _ := item["parameters"].([]any)
			own, _ := o["parameters"].([]any)
			for _, x := range slices.Concat(shared, own) {
				q := obj(resolve(doc, x, 0))
				switch q["in"] {
				case "body":
					fields(doc, q["schema"], op.Body, 0)
				case "query":
					if v := enum(doc, q); len(v) > 0 {
						op.Query[fmt.Sprint(q["name"])] = v
					} else if n, ok := q["name"].(string); ok && !slices.Contains(op.Asks, n) {
						op.Asks = append(op.Asks, n)
					}
				}
			}
			for ct, c := range obj(obj(resolve(doc, o["requestBody"], 0))["content"]) {
				if strings.Contains(ct, "json") {
					fields(doc, obj(c)["schema"], op.Body, 0)
				}
			}
			s.Ops = append(s.Ops, op)
		}
	}
	if len(s.Ops) == 0 {
		return nil, errors.New("the API description has no operations")
	}
	return s, nil
}

func obj(v any) object { o, _ := v.(object); return o }

func resolve(doc object, v any, depth int) any {
	ref, ok := obj(v)["$ref"].(string)
	if !ok || depth > maxDepth || !strings.HasPrefix(ref, "#/") {
		return v
	}
	var at any = doc
	for _, k := range strings.Split(ref[2:], "/") {
		at = obj(at)[strings.NewReplacer("~1", "/", "~0", "~").Replace(k)]
	}
	return resolve(doc, at, depth+1)
}

func fields(doc object, schema any, into map[string]string, depth int) {
	if depth > maxDepth {
		return
	}
	s := obj(resolve(doc, schema, 0))
	for _, k := range []string{"allOf", "anyOf", "oneOf"} {
		l, _ := s[k].([]any)
		for _, x := range l {
			fields(doc, x, into, depth+1)
		}
	}
	for k, v := range obj(s["properties"]) {
		into[k] = kind(doc, v)
	}
}

func kind(doc object, v any) string {
	o := obj(resolve(doc, v, 0))
	switch t := o["type"].(type) {
	case string:
		return t
	case []any: // OpenAPI 3.1: ["string", "null"]
		for _, x := range t {
			if x != "null" {
				return fmt.Sprint(x)
			}
		}
	}
	l, _ := o["anyOf"].([]any)
	for _, x := range l {
		if k := obj(resolve(doc, x, 0))["type"]; k != nil && k != "null" {
			return fmt.Sprint(k)
		}
	}
	if o["items"] != nil {
		return "array"
	}
	return "object"
}

func enum(doc object, q object) []string {
	var out []string
	sch := obj(resolve(doc, q["schema"], 0))
	for _, h := range []object{q, obj(q["items"]), sch, obj(resolve(doc, sch["items"], 0))} {
		l, _ := h["enum"].([]any)
		for _, v := range l {
			if s := fmt.Sprint(v); s != "" && !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return out
}

// Find gives the described address that a request belongs to: /tasks/{task}/x
// is an example of /{kind}/{id}/x. Without one, it gives the path back.
func (s *Spec) Find(method, path string) string {
	have := strings.Split(path, "/")
	best, score := path, -1
	for _, o := range s.Ops {
		want := strings.Split(o.Path, "/")
		if o.Method != method || len(want) != len(have) {
			continue
		}
		n := 0
		for i, w := range want {
			switch {
			case strings.Contains(w, "{"):
			case w == have[i]:
				n++
			default:
				n = -1
			}
			if n < 0 {
				break
			}
		}
		if n > score {
			best, score = o.Path, n
		}
	}
	return best
}
