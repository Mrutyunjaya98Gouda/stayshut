package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/Mrutyunjaya98Gouda/stayshut/internal/spec"
	"github.com/Mrutyunjaya98Gouda/stayshut/internal/target"
)

// view is what one reading operation shows the owner of a set: every place and
// value in the answer, with how often.
type view map[place]int

type place struct{ path, value string }

// base is what the owner sees before anybody changed something.
type base struct {
	views [2]map[string]view // side and operation
	noise map[[2]string]bool // operation and path that change by themselves
}

// look asks one version for one view. It gives nil if the set has no example.
func (e *engine) look(ctx context.Context, p *pair, i int, set string, op spec.Op) (view, error) {
	cs, _ := e.cases(p, op, set, "")
	if len(cs) == 0 {
		return nil, nil
	}
	r, err := p.sides()[i].Call(ctx, e.cfg.Owner(set), op.Method, cs[0].path[i], cs[0].rec[i])
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	e.res.Requests++
	e.mu.Unlock()
	out := view{{"status", fmt.Sprint(r.Status)}: 1}
	v := target.Decode(r.Body)
	if v == nil {
		out[place{"size of the answer", fmt.Sprint(len(r.Body))}]++
	}
	target.Leaves(v, func(path string, x any) {
		s := moment.ReplaceAllString(fmt.Sprint(x), "some time")
		if t, ok := p.secrets[i][s]; ok {
			s = t.Set + t.Name
		}
		out[place{path, s}]++
	})
	return out, nil
}

// lookAll asks for several views at once.
func (e *engine) lookAll(ctx context.Context, p *pair, i int, set string, ops []spec.Op) (map[string]view, error) {
	views, errs := make([]view, len(ops)), make([]error, len(ops))
	few := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for n, op := range ops {
		wg.Go(func() {
			few <- struct{}{}
			defer func() { <-few }()
			views[n], errs[n] = e.look(ctx, p, i, set, op)
		})
	}
	wg.Wait()
	out := map[string]view{}
	for n, op := range ops {
		out[opName(op)] = views[n]
	}
	return out, errors.Join(errs...)
}

// diff lists what is gone and what is new, without the noise.
func (b *base) diff(op string, before, after view) map[string]string {
	out := map[string]string{}
	one := func(sign string, x, y view) {
		for k, n := range x {
			if n > y[k] && !b.noise[[2]string{op, k.path}] {
				c := k.path + ": " + sign
				if v, ok := out[c]; !ok || k.value < v {
					out[c] = k.value
				}
			}
		}
	}
	one("lost", before, after)
	one("new", after, before)
	return out
}

// before finds out what the owner of a set sees in a fresh state. Looking
// twice shows what changes by itself.
func (e *engine) before(ctx context.Context, p *pair, set string) (*base, error) {
	if b := p.base[set]; b != nil {
		return b, nil
	}
	b := &base{noise: map[[2]string]bool{}}
	var again [2]map[string]view
	for _, to := range []*[2]map[string]view{&b.views, &again} {
		p.dirty = true
		if err := e.reset(ctx, p); err != nil {
			return nil, err
		}
		for i := range to {
			var err error
			if to[i], err = e.lookAll(ctx, p, i, set, e.reads); err != nil {
				return nil, err
			}
		}
	}
	for i := range again {
		for op, v := range again[i] {
			for c := range b.diff(op, b.views[i][op], v) {
				path, _, _ := strings.Cut(c, ": ")
				b.noise[[2]string{op, path}] = true
			}
		}
	}
	p.base[set] = b
	return b, nil
}

// effect tells what a request that both versions accepted changed for the
// owner of a set, if the old version changed nothing at all for them. again
// repeats the request from a fresh start.
func (e *engine) effect(ctx context.Context, p *pair, set string, op spec.Op, again func() error) ([]string, error) {
	if p.base[set] == nil {
		if _, err := e.before(ctx, p, set); err != nil {
			return nil, err
		}
		if err := again(); err != nil {
			return nil, err
		}
	}
	b := p.base[set]
	// A change shows first at the addresses that resemble the request.
	order := slices.SortedStableFunc(slices.Values(e.reads), func(x, y spec.Op) int {
		return cmp.Compare(alike(y.Path, op.Path), alike(x.Path, op.Path))
	})
	for part := range slices.Chunk(order, 6) {
		views, err := e.lookAll(ctx, p, 0, set, part)
		if err != nil {
			return nil, err
		}
		for o, v := range views {
			if len(b.diff(o, b.views[0][o], v)) > 0 {
				return nil, nil
			}
		}
	}
	views, err := e.lookAll(ctx, p, 1, set, order)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, o := range order {
		n := opName(o)
		for c, value := range b.diff(n, b.views[1][n], views[n]) {
			out = append(out, fmt.Sprintf("%s %s %q", n, c, cut(value, 60)))
		}
	}
	slices.Sort(out)
	return out, nil
}

// alike counts how many parts two addresses share at their start.
func alike(a, b string) int {
	x, y := strings.Split(a, "/"), strings.Split(b, "/")
	n := 0
	for n < min(len(x), len(y)) && (x[n] == y[n] || strings.HasPrefix(x[n], "{") && strings.HasPrefix(y[n], "{")) {
		n++
	}
	return n
}

func cut(s string, most int) string {
	if r := []rune(s); len(r) > most {
		return string(r[:most]) + "…"
	}
	return s
}
