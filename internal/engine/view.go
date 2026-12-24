package engine

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Mrutyunjaya98Gouda/stayshut/internal/target"
)

// view is everything the owner of a set sees: place and value, with how often.
type view map[place]int

type place struct{ op, path, value string }

func (e *engine) look(ctx context.Context, p *pair, set string) (*[2]view, error) {
	out := [2]view{{}, {}}
	for _, op := range e.reads {
		cs, _ := e.cases(p, op, set, "")
		if len(cs) == 0 {
			continue
		}
		r, err := e.both(ctx, p, e.cfg.Owner(set), op, cs[0])
		if err != nil {
			return nil, err
		}
		for i := range r {
			v := target.Decode(r[i].Body)
			if v == nil {
				out[i][place{opName(op), "size of the answer", fmt.Sprint(len(r[i].Body))}]++
			}
			target.Leaves(v, func(path string, x any) {
				s := moment.ReplaceAllString(fmt.Sprint(x), "some time")
				if t, ok := p.secrets[i][s]; ok {
					s = t.Set + t.Name
				}
				out[i][place{opName(op), path, s}]++
			})
			out[i][place{opName(op), "status", fmt.Sprint(r[i].Status)}]++
		}
	}
	return &out, nil
}

type change struct{ sign, op, path string }

func diff(a, b view, noise map[[2]string]bool) map[change]string {
	out := map[change]string{}
	one := func(sign string, a, b view) {
		for k, n := range a {
			if n > b[k] && !noise[[2]string{k.op, k.path}] {
				c := change{sign, k.op, k.path}
				if old, ok := out[c]; !ok || k.value < old {
					out[c] = k.value
				}
			}
		}
	}
	one("lost", a, b)
	one("new", b, a)
	return out
}

// effect tells what a request that both versions accepted changed for the
// owner of a set, only in the new version. unsure: the old version changed
// something as well.
func (e *engine) effect(ctx context.Context, p *pair, set string) (out []string, unsure bool, err error) {
	after, err := e.look(ctx, p, set)
	if err != nil {
		return nil, false, err
	}
	base, noise := p.base[set], p.noise[set]
	if base == nil {
		// Looking twice shows what changes by itself.
		var twice [2]*[2]view
		for i := range twice {
			p.dirty = true
			if err := e.reset(ctx, p); err != nil {
				return nil, false, err
			}
			if twice[i], err = e.look(ctx, p, set); err != nil {
				return nil, false, err
			}
		}
		base, noise = twice[0], map[[2]string]bool{}
		for i := range base {
			for c := range diff(twice[0][i], twice[1][i], nil) {
				noise[[2]string{c.op, c.path}] = true
			}
		}
		p.base[set], p.noise[set] = base, noise
	}
	// Only places that both versions have can be compared.
	places := [2]map[[2]string]bool{{}, {}}
	for i := range base {
		for _, v := range []view{base[i], after[i]} {
			for k := range v {
				places[i][[2]string{k.op, k.path}] = true
			}
		}
	}
	old, fresh := diff(base[0], after[0], noise), diff(base[1], after[1], noise)
	oldAt := map[[2]string]bool{}
	for c := range old {
		oldAt[[2]string{c.op, c.path}] = true
	}
	for _, c := range slices.SortedFunc(maps.Keys(fresh), func(a, b change) int {
		return strings.Compare(a.op+a.path+a.sign, b.op+b.path+b.sign)
	}) {
		at := [2]string{c.op, c.path}
		if places[0][at] && !oldAt[at] {
			out = append(out, fmt.Sprintf("%s %s: %s %q", c.op, c.path, c.sign, cut(fresh[c])))
		}
	}
	return out, len(old) > 0, nil
}

func cut(s string) string {
	if r := []rune(s); len(r) > 60 {
		return string(r[:60]) + "…"
	}
	return s
}
