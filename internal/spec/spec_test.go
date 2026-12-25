package spec

import (
	"reflect"
	"testing"
)

const swagger = `{"basePath":"/api/","paths":{"/notes/{id}":{"parameters":[{"$ref":"#/parameters/kind"}],
"get":{"parameters":[{"name":"sort","in":"query","type":"array","items":{"enum":["a","b"]}}]},
"put":{"parameters":[{"in":"body","name":"x","schema":{"$ref":"#/definitions/a~1b"}}]},"options":{}}},
"parameters":{"kind":{"name":"kind","in":"query","enum":["x"]}},
"definitions":{"a/b":{"allOf":[{"$ref":"#/definitions/base"},{"properties":{"tag_ids":{"type":"array"}}}]},"base":{"properties":{"title":{"type":"string"},"folder_id":{"type":"integer"}}}}}`

const openapi = `
openapi: 3.1.0
servers: [{url: "https://example.invalid/v1"}]
paths:
  /b: {post: {requestBody: {content: {application/json: {schema: {$ref: "#/components/schemas/B"}}, text/plain: {schema: {properties: {no: {}}}}}}}}
  /a: {get: {parameters: [{name: view, in: query, schema: {enum: [1, 2]}}, {name: note_id, in: query, schema: {type: integer}}]}}
components: {schemas: {B: {properties: {a_id: {type: [integer, "null"]}, b_id: {anyOf: [{type: "null"}, {type: string}]}, me: {$ref: "#/components/schemas/B"}}}}}
`

// A description must not be able to lead the requests to another computer.
func TestBase(t *testing.T) {
	for in, want := range map[string]string{"/api/": "/api", "api": "/api", "@example.org": "/@example.org", "//example.org": "/example.org", "": "", "/": ""} {
		s, err := Parse([]byte(`{"basePath":"` + in + `","paths":{"/a":{"get":{}}}}`))
		if err != nil || s.Base != want {
			t.Errorf("%q gives %+v %v", in, s, err)
		}
	}
}

func TestParse(t *testing.T) {
	for text, want := range map[string]*Spec{
		swagger: {Base: "/api", Ops: []Op{
			{"GET", "/notes/{id}", map[string]string{}, map[string][]string{"kind": {"x"}, "sort": {"a", "b"}}, nil},
			{"PUT", "/notes/{id}", map[string]string{"title": "string", "folder_id": "integer", "tag_ids": "array"}, map[string][]string{"kind": {"x"}}, nil}}},
		openapi: {Base: "/v1", Ops: []Op{
			{"GET", "/a", map[string]string{}, map[string][]string{"view": {"1", "2"}}, []string{"note_id"}},
			{"POST", "/b", map[string]string{"a_id": "integer", "b_id": "string", "me": "object"}, map[string][]string{}, nil}}},
	} {
		got, err := Parse([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got  %+v\nwant %+v", got, want)
		}
	}
	for _, bad := range []string{"", "{", "[]", "{}", `{"paths":{"/a":{}}}`, `{"paths":{"/a":7}}`} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestFind(t *testing.T) {
	s := &Spec{Ops: []Op{{Method: "PUT", Path: "/{kind}/{id}/x"}, {Method: "PUT", Path: "/tasks/{id}/x"}, {Method: "GET", Path: "/tasks/{id}"}}}
	for _, x := range [][3]string{{"PUT", "/tasks/{task}/x", "/tasks/{id}/x"}, {"PUT", "/notes/5/x", "/{kind}/{id}/x"}, {"PUT", "/tasks/{id}", "/tasks/{id}"}, {"GET", "/none", "/none"}} {
		if got := s.Find(x[0], x[1]); got != x[2] {
			t.Errorf("%s %s: %s", x[0], x[1], got)
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(swagger))
	f.Add([]byte(openapi))
	f.Add([]byte(`{"paths":{"/a":{"put":{"requestBody":{"$ref":"#/x"}}}},"x":{"$ref":"#/x"}}`))
	f.Fuzz(func(_ *testing.T, b []byte) { _, _ = Parse(b) })
}
