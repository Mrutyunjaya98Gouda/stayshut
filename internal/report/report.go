// Package report writes a result for people, scripts and code hosts.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"

	"github.com/Mrutyunjaya98Gouda/stayshut/internal/engine"
)

// JSON writes everything.
func JSON(w io.Writer, r *engine.Result) error {
	e := json.NewEncoder(w)
	e.SetIndent("", "  ")
	e.SetEscapeHTML(false)
	return e.Encode(r)
}

type group struct {
	do, kind string
	list     []engine.Finding
}

func groups(l []engine.Finding) []group {
	var out []group
	for _, f := range l {
		i := slices.IndexFunc(out, func(g group) bool { return g.do == f.Do && g.kind == f.Kind })
		if i < 0 {
			out, i = append(out, group{f.Do, f.Kind, nil}), len(out)
		}
		out[i].list = append(out[i].list, f)
	}
	return out
}

func headline(g group) string {
	who := []string{}
	for _, f := range g.list {
		if !slices.Contains(who, f.Who) {
			who = append(who, f.Who)
		}
	}
	people := strings.Join(who, ", ")
	switch g.kind {
	case engine.Read:
		return people + " can now read what the old version did not show"
	case engine.Write:
		return people + " can now do what the old version refused"
	case engine.Effect:
		return people + " can now change something of others with this"
	}
	return g.list[0].Note
}

// lead says what is special about a group. What is unclear must not read like
// a fact.
func lead(g group, sure bool) string {
	if sure || g.kind == engine.Header {
		return headline(g)
	}
	return "maybe: " + headline(g) + "\n     but: " + or(g.list[0].Note, "nobody knows")
}

// Doors counts the groups, which is what a person has to look at.
func Doors(l []engine.Finding) int { return len(groups(l)) }

// Text writes for people.
func Text(w io.Writer, r *engine.Result, all bool) error {
	var b strings.Builder
	section := func(title string, l []engine.Finding, sure bool) {
		if len(l) == 0 {
			return
		}
		fmt.Fprintf(&b, "%s\n\n", title)
		for i, g := range groups(l) {
			f := g.list[0]
			do := strings.TrimPrefix(g.do, "HEADER /")
			fmt.Fprintf(&b, "%3d. %s\n     %s\n", i+1, do, lead(g, sure))
			if g.kind == engine.Header {
				fmt.Fprintf(&b, "     seen at %s\n\n", f.With)
				continue
			}
			fmt.Fprintf(&b, "     example: %s sends %s", f.Who, f.URL)
			if f.Body != "" {
				fmt.Fprintf(&b, "\n              with %s", f.Body)
			}
			fmt.Fprintf(&b, "\n              names: %s\n              old version %d, new version %d\n", or(f.With, "nothing"), f.Old, f.New)
			some(&b, "shows ", f.Shows)
			some(&b, "the owner now sees ", f.Change)
			if f.Note != "" && sure {
				fmt.Fprintf(&b, "              note: %s\n", f.Note)
			}
			if f.Reason != "" {
				fmt.Fprintf(&b, "              accepted: %s\n", f.Reason)
			}
			if n := len(g.list) - 1; n > 0 {
				fmt.Fprintf(&b, "              and %d more requests of this kind, see --json\n", n)
			}
			b.WriteString("\n")
		}
	}
	section("OPENED: refused by the old version, allowed by the new one", r.Opened, true)
	section("UNCLEAR: look at these yourself", r.Unclear, false)
	section("ACCEPTED in the configuration", r.Accepted, true)
	names := func(title string, l []string) {
		if len(l) == 0 {
			return
		}
		fmt.Fprintf(&b, "%s: %d\n", title, len(l))
		if all {
			for _, x := range l {
				fmt.Fprintf(&b, "     %s\n", x)
			}
		}
	}
	fmt.Fprintf(&b, "Compared as %s: %d operations, %d requests, %.0f seconds.\n", strings.Join(r.PeopleUsed, ", "), len(r.Tested), r.Requests, r.Seconds)
	if len(r.Unproven) > 0 {
		fmt.Fprintf(&b, "Nobody knows if the login works for: %s. %s\n", strings.Join(r.Unproven, ", "), unproven)
	}
	if len(r.Unseen) > 0 {
		fmt.Fprintf(&b, "Planted texts that their owner is never shown, so nobody would notice if others are: %d. See: stayshut check\n", len(r.Unseen))
	}
	var un []string
	for _, u := range r.Untested {
		un = append(un, u.Do+" ("+u.Why+")")
	}
	names("Not really tested, because it does not work for the owner either", un)
	names("Not compared, because only the new version has it", r.OnlyNew)
	names("Not compared, because the description of the new version no longer names it", r.OnlyOld)
	names("Skipped by the configuration", r.Skipped)
	if !all && len(un)+len(r.OnlyNew)+len(r.OnlyOld)+len(r.Skipped) > 0 {
		b.WriteString("Use --all to see their names.\n")
	}
	if n := Doors(r.Opened); n > 0 {
		fmt.Fprintf(&b, "\nResult: %d opened", n)
		if n := Doors(r.Unclear); n > 0 {
			fmt.Fprintf(&b, ", %d unclear", n)
		}
		b.WriteString(".\n")
	} else if n := Doors(r.Unclear); n > 0 {
		fmt.Fprintf(&b, "\nResult: no opened door found in what was tested, but %d unclear. Look at them.\n", n)
	} else {
		b.WriteString("\nResult: no opened door found in what was tested. That is no proof that there is none.\n")
	}
	_, err := io.WriteString(w, printable(b.String()))
	return err
}

// printable keeps what a program answered from steering the terminal.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && (r < ' ' || r >= 0x7f && r < 0xa0 || unicode.Is(unicode.Cf, r)) {
			return '.'
		}
		return r
	}, s)
}

func or(a, b string) string {
	if a == "" {
		return b
	}
	return a
}

func some(b *strings.Builder, lead string, l []string) {
	const most = 5
	for _, x := range l[:min(len(l), most)] {
		fmt.Fprintf(b, "              %s%s\n", lead, x)
	}
	if len(l) > most {
		fmt.Fprintf(b, "              and %d more\n", len(l)-most)
	}
}

// SARIF writes the format that code hosts show next to a change. file is the
// configuration, because an opened door has no line in the source.
func SARIF(w io.Writer, r *engine.Result, version, file string) error {
	type m = map[string]any
	text := map[string]string{
		engine.Read:   "The new version shows data that the old one did not show",
		engine.Write:  "The new version accepts a change that the old one refused",
		engine.Effect: "The new version lets a request change something of others",
		engine.Header: "A protection header or cookie flag is gone",
	}
	var rules, results []m
	for _, k := range []string{engine.Read, engine.Write, engine.Effect, engine.Header} {
		rules = append(rules, m{"id": "opened-" + k, "shortDescription": m{"text": text[k]}})
	}
	add := func(l []engine.Finding, level string, sure bool) {
		for _, g := range groups(l) {
			f := g.list[0]
			msg := fmt.Sprintf("%s: %s.", strings.TrimPrefix(g.do, "HEADER /"), strings.ReplaceAll(lead(g, sure), "\n    ", ","))
			if g.kind != engine.Header {
				msg += fmt.Sprintf(" Example: %s sends %s, old version %d, new version %d.", f.Who, f.URL, f.Old, f.New)
			}
			results = append(results, m{"ruleId": "opened-" + g.kind, "level": level, "message": m{"text": printable(msg)},
				"locations":           []m{{"physicalLocation": m{"artifactLocation": m{"uri": file}, "region": m{"startLine": 1}}}},
				"partialFingerprints": m{"door/v1": g.kind + " " + g.do}})
		}
	}
	results = []m{}
	add(r.Opened, "error", true)
	add(r.Unclear, "note", false)
	e := json.NewEncoder(w)
	e.SetIndent("", "  ")
	return e.Encode(m{"$schema": "https://json.schemastore.org/sarif-2.1.0.json", "version": "2.1.0", "runs": []m{{
		"tool":    m{"driver": m{"name": "StayShut", "version": version, "rules": rules}},
		"results": results}}})
}

const unproven = "Give each person a set and a sample that a visitor can't read."

// Check writes what a run could test.
func Check(w io.Writer, r *engine.Result) error {
	var b strings.Builder
	fmt.Fprintf(&b, "Both versions start and the sample data can be created.\n\nWork for their owner in both versions, so they can be tested: %d\n", len(r.Tested))
	for _, x := range r.Tested {
		fmt.Fprintf(&b, "     %s\n", x)
	}
	fmt.Fprintf(&b, "\nDo not work for their owner, so others being refused would prove nothing: %d\n", len(r.Untested))
	for _, x := range r.Untested {
		fmt.Fprintf(&b, "     %s (%s)\n", x.Do, x.Why)
	}
	if len(r.Unproven) > 0 {
		fmt.Fprintf(&b, "\nNobody knows if the login works for: %s\n     %s\n", strings.Join(r.Unproven, ", "), unproven)
	}
	if len(r.Unseen) > 0 {
		fmt.Fprintf(&b, "\nPlanted texts that their owner is never shown. Right for passwords; otherwise a later sample may have replaced them: %d\n", len(r.Unseen))
		for _, x := range r.Unseen {
			fmt.Fprintf(&b, "     %s\n", x)
		}
	}
	b.WriteString("\nAdd samples for the ones that matter to you, or name them under skip.\n")
	_, err := io.WriteString(w, printable(b.String()))
	return err
}
