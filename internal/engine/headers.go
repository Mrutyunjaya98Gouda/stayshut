package engine

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/Mrutyunjaya98Gouda/stayshut/internal/target"
)

var guards = []string{"Content-Security-Policy", "Strict-Transport-Security", "X-Frame-Options", "X-Content-Type-Options", "Referrer-Policy",
	"Cross-Origin-Opener-Policy", "Cross-Origin-Resource-Policy", "Cross-Origin-Embedder-Policy", "Permissions-Policy"}

var nonce = regexp.MustCompile(`nonce-[^' ;]+`) // new in every answer

var ownPort = regexp.MustCompile(`(127\.0\.0\.1|localhost):\d+`) // each version has its own

func steady(s string) string {
	return ownPort.ReplaceAllString(nonce.ReplaceAllString(s, "nonce"), "$1")
}

// noteHeaders compares protections that an answer carries.
func (e *engine) noteHeaders(do string, old, fresh http.Header) {
	e.mu.Lock()
	defer e.mu.Unlock()
	add := func(name, what string, sure bool) {
		k := name + "\n" + what
		if e.head[k] == nil {
			e.head[k] = &lost{name: name, what: what, sure: sure}
		}
		if !slices.Contains(e.head[k].at, do) {
			e.head[k].at = append(e.head[k].at, do)
		}
	}
	for _, g := range guards {
		a, b := steady(old.Get(g)), steady(fresh.Get(g))
		switch {
		case a != "" && b == "":
			add(g, "is gone, it was "+cut(a, 60), true)
		case a != "" && a != b:
			add(g, "changed from "+cut(a, 60)+" to "+cut(b, 60), false)
		}
	}
	const origin = "Access-Control-Allow-Origin"
	if a, b := old.Get(origin), fresh.Get(origin); a != b && (b == "*" || b == target.Elsewhere) {
		add(origin, "now lets any website read the answer", true)
	}
	const login = "Access-Control-Allow-Credentials"
	if fresh.Get(origin) == target.Elsewhere && fresh.Get(login) == "true" && old.Get(login) != "true" {
		add(login, "now lets any website ask with the login of the visitor", true)
	}
	was := map[string]*http.Cookie{}
	for _, c := range (&http.Response{Header: old}).Cookies() {
		was[c.Name] = c
	}
	for _, c := range (&http.Response{Header: fresh}).Cookies() {
		o := was[c.Name]
		if o == nil {
			continue
		}
		var gone []string
		if o.HttpOnly && !c.HttpOnly {
			gone = append(gone, "HttpOnly")
		}
		if o.Secure && !c.Secure {
			gone = append(gone, "Secure")
		}
		if o.SameSite != c.SameSite && (o.SameSite == http.SameSiteStrictMode || o.SameSite == http.SameSiteLaxMode && c.SameSite != http.SameSiteStrictMode) {
			gone = append(gone, "SameSite")
		}
		if len(gone) > 0 {
			add("Set-Cookie", "cookie "+c.Name+" lost "+strings.Join(gone, ", "), true)
		}
	}
}

type lost struct {
	name, what string
	sure       bool
	at         []string
}

func (e *engine) headers(p *pair) {
	for who, r := range p.old.Logins {
		if n, ok := p.fresh.Logins[who]; ok {
			e.noteHeaders("the login", r.Header, n.Header)
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, l := range e.head {
		slices.Sort(l.at)
		f := Finding{Kind: Header, Who: "everyone", Do: "HEADER /" + l.name, With: fmt.Sprintf("%s, and %d more", l.at[0], len(l.at)-1), Note: l.what}
		if len(l.at) == 1 {
			f.With = l.at[0]
		}
		if l.sure {
			e.open(f)
		} else {
			e.res.Unclear = append(e.res.Unclear, f)
		}
	}
}
