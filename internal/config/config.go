// Package config reads the file that tells StayShut how to start the two
// versions, who the test people are and which sample data to create.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config is one stayshut.yaml.
type Config struct {
	Version int               `yaml:"version"`
	API     string            `yaml:"api"`  // address on the running program, or a file
	Base    string            `yaml:"base"` // put before every address; empty means: from the API description
	Ready   string            `yaml:"ready"`
	Env     map[string]string `yaml:"env"`
	// Pass names variables of the caller that the programs may see.
	Pass     []string        `yaml:"pass"`
	Old      Program         `yaml:"old"`
	New      Program         `yaml:"new"`
	Everyone Person          `yaml:"everyone"` // what all people have in common
	People   Ordered[Person] `yaml:"people"`
	Sets     Ordered[string] `yaml:"sets"`
	Targets  []string        `yaml:"targets"`
	Samples  []Step          `yaml:"samples"`
	Links    []Step          `yaml:"links"`
	// Examples are bodies that work, for operations that no sample uses. They
	// are not sent while the sample data is made.
	Examples []Step            `yaml:"examples"`
	Kinds    map[string]string `yaml:"kinds"` // parameter or field to kind; "=x|y" are the fixed values x and y
	Skip     []string          `yaml:"skip"`
	// Queries are more ways to ask, such as "GET /notes?all=true".
	Queries []string `yaml:"queries"`
	Accept  []Accept `yaml:"accept"`

	Dir string `yaml:"-"` // folder of the file
}

// Program says how one version is started. {port} and {dir} are filled in.
type Program struct {
	Start   []string          `yaml:"start"`
	Stop    []string          `yaml:"stop"`
	Save    []string          `yaml:"save"`
	Restore []string          `yaml:"restore"`
	Env     map[string]string `yaml:"env"`
}

// Person is a test user. Nobody (not logged in) always exists besides them.
type Person struct {
	Signup  *Step             `yaml:"signup"`
	Login   *Step             `yaml:"login"`
	Basic   string            `yaml:"basic"`  // password for HTTP basic authentication
	Token   string            `yaml:"token"`  // where the token is in the answer to the login
	Header  string            `yaml:"header"` // default "Authorization: Bearer {token}"
	Headers map[string]string `yaml:"headers"`
	Cookies bool              `yaml:"cookies"` // keep the cookies of the login instead of a token
	Helper  bool              `yaml:"helper"`  // only prepares the sample data, such as an administrator
}

// Step is one request that prepares the sample data.
type Step struct {
	As     string            `yaml:"as"`
	Do     string            `yaml:"do"`
	Body   any               `yaml:"body"`
	Form   map[string]string `yaml:"form"`
	Upload map[string]string `yaml:"upload"`
	Save   string            `yaml:"save"`
	ID     string            `yaml:"id"`
}

// Accept is a door that was opened on purpose.
type Accept struct {
	Do     string   `yaml:"do"`
	Who    []string `yaml:"who"`
	Reason string   `yaml:"reason"`
}

// Ordered is a YAML map that keeps the order of the file.
type Ordered[T any] struct {
	Keys []string
	Map  map[string]T
}

// UnmarshalYAML keeps the order of the keys and refuses a repeated one.
func (o *Ordered[T]) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: expected names with values", n.Line)
	}
	o.Map = map[string]T{}
	for i := 0; i < len(n.Content); i += 2 {
		k := n.Content[i].Value
		if _, ok := o.Map[k]; ok {
			return fmt.Errorf("line %d: %q appears twice", n.Content[i].Line, k)
		}
		// A nested Decode forgets KnownFields, so unknown names are checked here.
		b, err := yaml.Marshal(n.Content[i+1])
		if err != nil {
			return err
		}
		var v T
		d := yaml.NewDecoder(bytes.NewReader(b))
		d.KnownFields(true)
		if err := d.Decode(&v); err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("%s (line %d): %w", k, n.Content[i].Line, err)
		}
		o.Keys, o.Map[k] = append(o.Keys, k), v
	}
	return nil
}

var name = regexp.MustCompile(`^[a-z]{2,20}$`)

// Nobody is the name of the visitor who is not logged in.
const Nobody = "nobody"

// Load reads and checks a file.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c, err := Parse(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	c.Dir = filepath.Dir(abs)
	return c, nil
}

// Parse checks the text of a configuration.
func Parse(b []byte) (*Config, error) {
	c := &Config{}
	d := yaml.NewDecoder(bytes.NewReader(b))
	d.KnownFields(true)
	if err := d.Decode(c); err != nil {
		return nil, err
	}
	if c.Version != 1 {
		return nil, errors.New("version must be 1")
	}
	if c.API == "" {
		return nil, errors.New("api is missing: the address or file of the OpenAPI description")
	}
	for n, p := range map[string]Program{"old": c.Old, "new": c.New} {
		if len(p.Start) == 0 {
			return nil, fmt.Errorf("%s.start is missing: the command that starts the %s version", n, n)
		}
		if !strings.Contains(strings.Join(p.Start, " ")+fmt.Sprint(p.Env, c.Env), "{port}") {
			return nil, fmt.Errorf("%s: {port} must appear in start or env, or both versions would use the same port", n)
		}
		if (len(p.Save) == 0) != (len(p.Restore) == 0) {
			return nil, fmt.Errorf("%s: save and restore belong together", n)
		}
	}
	if len(c.People.Keys) == 0 {
		return nil, errors.New("people is empty")
	}
	for i, k := range c.People.Keys {
		p := c.People.Map[k].with(c.Everyone)
		c.People.Map[k] = p
		if !name.MatchString(k) || k == Nobody {
			return nil, fmt.Errorf("people: %q must be 2 to 20 small letters and not %q", k, Nobody)
		}
		if p.Login == nil && len(p.Headers) == 0 && p.Basic == "" {
			return nil, fmt.Errorf("people: %s needs login, basic or headers", k)
		}
		if p.Login != nil && p.Token == "" && !p.Cookies {
			return nil, fmt.Errorf("people: %s needs token (where it is in the answer) or cookies: true", k)
		}
		for _, st := range []*Step{p.Signup, p.Login} {
			if st == nil {
				continue
			}
			if _, _, err := st.Request(); err != nil {
				return nil, fmt.Errorf("people: %s: %w", k, err)
			}
			if st.As != "" && !slices.Contains(c.People.Keys[:i+1], st.As) {
				return nil, fmt.Errorf("people: %s: %q must be named before", k, st.As)
			}
		}
	}
	if len(c.Sets.Keys) == 0 {
		return nil, errors.New("sets is empty: name at least one set of sample data and its owner")
	}
	for _, k := range c.Sets.Keys {
		if !name.MatchString(k) {
			return nil, fmt.Errorf("sets: %q must be 2 to 20 small letters", k)
		}
		if _, ok := c.People.Map[k]; ok && c.Sets.Map[k] != k {
			return nil, fmt.Errorf("sets: %q has the name of a person who does not own it", k)
		}
		if _, ok := c.People.Map[c.Sets.Map[k]]; !ok {
			return nil, fmt.Errorf("sets: the owner %q of %s is not in people", c.Sets.Map[k], k)
		}
	}
	if len(c.Targets) == 0 {
		c.Targets = c.Sets.Keys[:1]
	}
	for _, t := range c.Targets {
		if !slices.Contains(c.Sets.Keys, t) {
			return nil, fmt.Errorf("targets: %q is not in sets", t)
		}
	}
	for _, l := range [][]Step{c.Samples, c.Links, c.Examples} {
		for _, s := range l {
			if _, _, err := s.Request(); err != nil {
				return nil, err
			}
			if s.As != "" {
				if _, ok := c.People.Map[s.As]; !ok {
					return nil, fmt.Errorf("%s: %q is not in people", s.Do, s.As)
				}
			}
		}
	}
	for _, s := range c.Links {
		if s.As == "" {
			return nil, fmt.Errorf("links: %s needs as: who does it", s.Do)
		}
	}
	for _, q := range c.Queries {
		if f := strings.Fields(q); len(f) != 2 || f[0] != "GET" || !strings.Contains(f[1], "?") {
			return nil, fmt.Errorf("queries: %q must look like: GET /notes?all=true", q)
		}
	}
	for _, a := range c.Accept {
		if a.Do == "" || strings.TrimSpace(a.Reason) == "" {
			return nil, errors.New("accept: every entry needs do and a reason")
		}
	}
	return c, nil
}

// with fills what the person leaves out from what everyone has.
func (p Person) with(all Person) Person {
	if p.Signup == nil {
		p.Signup = all.Signup
	}
	if p.Login == nil && len(p.Headers) == 0 {
		p.Login = all.Login
	}
	if p.Basic == "" {
		p.Basic = all.Basic
	}
	if p.Token == "" {
		p.Token = all.Token
	}
	if p.Header == "" {
		p.Header = all.Header
	}
	if len(p.Headers) == 0 {
		p.Headers = all.Headers
	}
	p.Cookies = p.Cookies || all.Cookies
	return p
}

// Kind looks up what a parameter or field stands for. A key such as
// "* /releases/* id" is only for some operations.
func (c *Config) Kind(method, path, name string) (string, bool) {
	for _, k := range slices.Sorted(maps.Keys(c.Kinds)) {
		if f := strings.Fields(k); len(f) == 3 && f[2] == name && Match(f[0]+" "+f[1], method, path) {
			return c.Kinds[k], true
		}
	}
	k, ok := c.Kinds[name]
	return k, ok
}

// Owner names the person behind a set. People own what carries their name.
func (c *Config) Owner(set string) string {
	if o, ok := c.Sets.Map[set]; ok {
		return o
	}
	return set
}

// Request splits "PUT /projects".
func (s Step) Request() (method, path string, err error) {
	f := strings.Fields(s.Do)
	if len(f) != 2 || !strings.HasPrefix(f[1], "/") {
		return "", "", fmt.Errorf("%q must look like: POST /notes", s.Do)
	}
	switch m := strings.ToUpper(f[0]); m {
	case "GET", "POST", "PUT", "PATCH", "DELETE":
		return m, f[1], nil
	}
	return "", "", fmt.Errorf("%q: unknown method", s.Do)
}

// Match tells whether a pattern such as "POST /user/*" covers an operation.
// Names in braces are ignored; * stands for anything.
func Match(pattern, method, path string) bool {
	f := strings.Fields(pattern)
	if len(f) == 1 {
		f = []string{"*", f[0]}
	}
	if len(f) != 2 || f[0] != "*" && !strings.EqualFold(f[0], method) {
		return false
	}
	p := regexp.QuoteMeta(Plain(f[1]))
	ok, _ := regexp.MatchString("^"+strings.ReplaceAll(p, `\*`, ".*")+"$", Plain(path))
	return ok
}

var braces = regexp.MustCompile(`\{[^}]*\}`)

// Plain removes the names in braces: /notes/{id} becomes /notes/{}.
func Plain(p string) string { return braces.ReplaceAllString(p, "{}") }
