// Package engine compares two versions of a program: which requests does the
// new one allow that the old one refused?
package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Mrutyunjaya98Gouda/stayshut/internal/config"
	"github.com/Mrutyunjaya98Gouda/stayshut/internal/spec"
	"github.com/Mrutyunjaya98Gouda/stayshut/internal/target"
)

// Kinds of findings.
const (
	Read   = "read"   // the new version shows more
	Write  = "write"  // the new version accepts a change that the old one refused
	Effect = "effect" // both accept it, but only in the new one something of others changes
	Header = "header" // a protection header or cookie flag is gone
)

// Finding is one opened door.
type Finding struct {
	Kind   string   `json:"kind"`
	Who    string   `json:"who"`
	Do     string   `json:"do"`             // the operation, GET /notes/{id}
	With   string   `json:"with,omitempty"` // whose things the request named
	URL    string   `json:"url,omitempty"`  // the request to the new version
	Body   string   `json:"body,omitempty"`
	Old    int      `json:"old_status,omitempty"`
	New    int      `json:"new_status,omitempty"`
	Shows  []string `json:"shows,omitempty"`   // foreign data in the new answer
	Change []string `json:"changes,omitempty"` // what changed for the owner
	Note   string   `json:"note,omitempty"`
	Reason string   `json:"accepted_because,omitempty"`

	nth int // place among the cases of this person and operation
}

// Untested is an operation without a verdict.
type Untested struct {
	Do  string `json:"do"`
	Why string `json:"why"`
}

// Result is the whole comparison.
type Result struct {
	Opened   []Finding  `json:"opened"`
	Unclear  []Finding  `json:"unclear"`
	Accepted []Finding  `json:"accepted"`
	Tested   []string   `json:"tested"`
	Untested []Untested `json:"untested"`
	OnlyNew  []string   `json:"only_in_new"`
	OnlyOld  []string   `json:"only_in_old"`
	Skipped  []string   `json:"skipped"`
	// Unproven are people whose login may not work.
	Unproven []string `json:"unproven_logins"`
	// Unseen are planted texts that no working operation shows to their owner.
	Unseen     []string `json:"unseen_texts"`
	Requests   int      `json:"requests"`
	Seconds    float64  `json:"seconds"`
	Restarts   int      `json:"restarts"`
	PeopleUsed []string `json:"people"`
}

// Options of a run.
type Options struct {
	Workers int
	Log     func(string)
	Temp    string
	// OnlyCheck stops after finding out what can be tested.
	OnlyCheck bool
	// Only limits the comparison to operations that match one of these.
	Only []string
}

type engine struct {
	cfg    *config.Config
	ops    []spec.Op // in both versions
	reads  []spec.Op // the GET operations that work for an owner
	people []string  // nobody first
	log    func(string)

	mu        sync.Mutex
	res       *Result
	works     map[string]bool            // operation to: it works for an owner
	why       map[string]string          // why not
	visible   map[string]map[string]bool // person to names of data that the old version shows them
	candidate []Finding
	head      map[string]*lost
	proof     map[string]proof   // person to a request that needs their login
	common    []spec.Op          // ops and those left out by --only
	shown     map[string]shown   // reading operation and set to what the owner saw
	careful   bool               // reading some address takes things away
	harmful   map[string]bool    // these addresses do, so start fresh after them
	seen      [2]map[string]bool // planted texts that an owner was shown
}

// proof is a reading operation that tells a person from a visitor. With text,
// both are answered, but only the person sees their planted texts.
type proof struct {
	op   spec.Op
	text bool
}

// shown is what a reading operation answered to the owner of a set.
type shown struct {
	op    spec.Op
	set   string
	texts [2]bool // it held planted texts
}

type pair struct {
	old, fresh *target.Side
	pool       pool
	secrets    [2]map[string]target.Text // without those that are the same everywhere
	base       map[string]*base
	dirty      bool
	used       bool // somebody asked something since the last start
	harmed     bool // by reading an address that takes things away
}

func (p *pair) sides() [2]*target.Side { return [2]*target.Side{p.old, p.fresh} }

// Run does the comparison.
func Run(ctx context.Context, c *config.Config, o Options) (res *Result, err error) {
	start := time.Now()
	e := &engine{cfg: c, log: o.Log, works: map[string]bool{}, why: map[string]string{}, visible: map[string]map[string]bool{}, head: map[string]*lost{}, proof: map[string]proof{}, shown: map[string]shown{}, harmful: map[string]bool{}, seen: [2]map[string]bool{{}, {}},
		res: &Result{Opened: []Finding{}, Unclear: []Finding{}, Accepted: []Finding{}, Untested: []Untested{}, Tested: []string{}}}
	if e.log == nil {
		e.log = func(string) {}
	}
	e.people = []string{config.Nobody}
	for _, k := range c.People.Keys {
		if !c.People.Map[k].Helper {
			e.people = append(e.people, k)
		}
	}
	e.res.PeopleUsed = e.people
	tmp, err := os.MkdirTemp(o.Temp, "stayshut-")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(tmp)) }()

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	pairs := make([]*pair, max(1, o.Workers))
	defer func() {
		for _, p := range pairs {
			if p != nil {
				err = errors.Join(err, p.old.Close(), p.fresh.Close())
			}
		}
	}()
	e.log(fmt.Sprintf("starting both versions and creating the sample data (%d at a time)", len(pairs)))
	var wg sync.WaitGroup
	for i := range pairs {
		wg.Go(func() {
			p, err := e.pair(ctx, filepath.Join(tmp, fmt.Sprint(i)))
			if err != nil {
				cancel(err)
				return
			}
			pairs[i] = p
		})
	}
	wg.Wait()
	if err := context.Cause(ctx); err != nil {
		return nil, err
	}
	e.operations(pairs[0], o.Only)
	if len(e.ops) == 0 {
		return nil, errors.New("the two versions have no operation in common that is not skipped")
	}
	for _, phase := range []struct {
		what string
		jobs func() []job
	}{
		{"checking which operations work for their owner", e.controls},
		{"reading as everyone", e.readJobs},
		{"changing as everyone", e.writeJobs},
		{"repeating what was found from a fresh start", e.confirmJobs},
	} {
		e.log(phase.what)
		if err := e.work(ctx, cancel, pairs, phase.jobs()); err != nil {
			return nil, err
		}
		if phase.what[:7] == "reading" {
			if err := e.harmless(ctx, pairs); err != nil {
				return nil, err
			}
			if e.careful {
				e.log("reading some address changes the sample data, so this starts again, with a fresh start after each of these")
				if err := e.findHarmful(ctx, pairs[0]); err != nil {
					return nil, err
				}
				e.candidate = nil
				if err := e.work(ctx, cancel, pairs, phase.jobs()); err != nil {
					return nil, err
				}
			}
			for _, p := range pairs {
				p.dirty = true
			}
		}
		if phase.what[:5] == "check" {
			for _, p := range pairs {
				if err := e.stillIn(ctx, p); err != nil {
					return nil, err
				}
			}
			if err := e.proveLogins(ctx, pairs[0]); err != nil {
				return nil, err
			}
			if o.OnlyCheck {
				break
			}
			if len(e.works) > 0 && len(e.proof) == 0 {
				return nil, errors.New("no login could be proven: no request works for a person and is refused to a visitor, so everything may be refused only because nobody is logged in; do logins outlive a restart of the program? See: stayshut check")
			}
		}
	}
	for _, p := range pairs {
		if err := e.stillIn(ctx, p); err != nil {
			return nil, err
		}
	}
	e.headers(pairs[0])
	for m, t := range pairs[0].old.Texts {
		if slices.Contains(c.Targets, t.Set) && !(e.seen[0][m] && e.seen[1][m]) {
			e.res.Unseen = append(e.res.Unseen, t.Set+": "+t.Name+" ("+m+")")
		}
	}
	slices.Sort(e.res.Unseen)
	e.finish()
	e.res.Seconds = time.Since(start).Seconds()
	return e.res, nil
}

type job func(context.Context, *pair) error

func (e *engine) work(ctx context.Context, cancel context.CancelCauseFunc, pairs []*pair, jobs []job) error {
	ch := make(chan job)
	var wg sync.WaitGroup
	for _, p := range pairs {
		wg.Go(func() {
			for j := range ch {
				if ctx.Err() != nil {
					continue
				}
				if err := j(ctx, p); err != nil {
					cancel(err)
				}
			}
		})
	}
	last := time.Now()
	for i, j := range jobs {
		ch <- j
		if time.Since(last) > 15*time.Second {
			last = time.Now()
			e.log(fmt.Sprintf("  %d%%", i*100/len(jobs)))
		}
	}
	close(ch)
	wg.Wait()
	return context.Cause(ctx)
}

func (e *engine) pair(ctx context.Context, dir string) (*pair, error) {
	p := &pair{base: map[string]*base{}}
	var errs [2]error
	var wg sync.WaitGroup
	wg.Go(func() { p.old, errs[0] = target.New(ctx, e.cfg, "old", filepath.Join(dir, "old")) })
	wg.Go(func() { p.fresh, errs[1] = target.New(ctx, e.cfg, "new", filepath.Join(dir, "new")) })
	wg.Wait()
	err := errors.Join(errs[:]...)
	if err == nil {
		p.pool, err = newPool(p.old.Objects, p.fresh.Objects)
	}
	if err != nil {
		for _, s := range p.sides() {
			if s != nil {
				err = errors.Join(err, s.Close())
			}
		}
		return nil, err
	}
	p.secrets = ownSecrets([2]map[string]target.Text{p.old.Secrets, p.fresh.Secrets})
	p.dirty = true // both are stopped after the sample data was saved
	return p, nil
}

// ownSecrets keeps the random values that tell sets apart in both versions. A
// value that is the same in both is a fixed word or a hash, and one that two
// sets share, such as the hash of the same file, belongs to nobody.
func ownSecrets(sides [2]map[string]target.Text) [2]map[string]target.Text {
	var usable [2]map[target.Text]bool
	for i, m := range sides {
		usable[i] = map[target.Text]bool{}
		for v, t := range m {
			if _, same := sides[1-i][v]; !same && t.Set != "" {
				usable[i][t] = true
			}
		}
	}
	out := [2]map[string]target.Text{{}, {}}
	for i, m := range sides {
		for v, t := range m {
			if usable[0][t] && usable[1][t] {
				out[i][v] = t
			}
		}
	}
	return out
}

func (e *engine) reset(ctx context.Context, p *pair) error {
	if !p.dirty && !p.harmed {
		return nil
	}
	for range 3 {
		if err := e.restart(ctx, p); err != nil {
			return err
		}
		if ok, err := e.awake(ctx, p); ok || err != nil {
			return err
		}
	}
	return errors.New("after a restart, the program answers its first address, but fails with errors of its own at others; try another address for ready")
}

// awake is false after a start that went half wrong. The program answers then,
// but with nothing but errors, which look like closed doors.
func (e *engine) awake(ctx context.Context, p *pair) (bool, error) {
	for _, who := range e.people {
		if _, ok := e.proof[who]; !ok {
			continue
		}
		_, r, err := e.loggedIn(ctx, p, who)
		p.dirty = p.dirty || failed(r)
		return !failed(r), err
	}
	return true, nil
}

func (e *engine) restart(ctx context.Context, p *pair) error {
	var errs [2]error
	var wg sync.WaitGroup
	for i, s := range p.sides() {
		wg.Go(func() { errs[i] = s.Reset(ctx) })
	}
	wg.Wait()
	p.dirty, p.used, p.harmed = false, false, false
	e.mu.Lock()
	e.res.Restarts += 2
	e.mu.Unlock()
	return errors.Join(errs[:]...)
}

func opName(o spec.Op) string { return o.Method + " " + o.Path }

func (e *engine) operations(p *pair, only []string) {
	key := func(o spec.Op) string { return o.Method + " " + config.Plain(o.Path) }
	inOld, inNew := map[string]bool{}, map[string]bool{}
	for _, o := range p.old.Spec.Ops {
		inOld[key(o)] = true
	}
	for _, o := range p.fresh.Spec.Ops {
		inNew[key(o)] = true
		named := func(l []string) bool {
			return slices.ContainsFunc(l, func(s string) bool { return config.Match(s, o.Method, o.Path) })
		}
		skip := named(e.cfg.Skip)
		if !skip && inOld[key(o)] {
			e.common = append(e.common, o)
		}
		skip = skip || len(only) > 0 && !named(only)
		switch {
		case skip:
			e.res.Skipped = append(e.res.Skipped, opName(o))
		case !inOld[key(o)]:
			e.res.OnlyNew = append(e.res.OnlyNew, opName(o))
		default:
			e.ops = append(e.ops, o)
		}
	}
	for _, o := range p.old.Spec.Ops {
		if !inNew[key(o)] {
			e.res.OnlyOld = append(e.res.OnlyOld, opName(o))
		}
	}
}

// both sends a request to the two versions as the same person.
func (e *engine) both(ctx context.Context, p *pair, who string, op spec.Op, c call) (r [2]target.Reply, err error) {
	var errs [2]error
	var wg sync.WaitGroup
	for i, s := range p.sides() {
		wg.Go(func() { r[i], errs[i] = s.Call(ctx, who, op.Method, c.path[i], c.rec[i]) })
	}
	wg.Wait()
	if err := errors.Join(errs[:]...); err != nil {
		return r, err
	}
	if op.Method != "GET" && (r[0].OK() || r[1].OK() || max(r[0].Status, r[1].Status) >= 500) { // an error may come half way
		p.dirty = true
	}
	p.used = true
	p.harmed = p.harmed || e.harmful[opName(op)]
	e.mu.Lock()
	e.res.Requests += 2
	e.mu.Unlock()
	return r, nil
}

// sure is like both, but if a request that should work does not, it tries again
// from a fresh start. An earlier request may have ended the login, also one
// that only reads.
func (e *engine) sure(ctx context.Context, p *pair, who string, op spec.Op, c call) (r [2]target.Reply, err error) {
	again := p.used
	if r, err = e.both(ctx, p, who, op, c); err != nil || r[0].OK() && r[1].OK() || !again || !refused(r[0].Status) && !refused(r[1].Status) && !failed(r) {
		return r, err
	}
	p.dirty = true
	if err := e.reset(ctx, p); err != nil {
		return r, err
	}
	return e.both(ctx, p, who, op, c)
}

func failed(r [2]target.Reply) bool { return max(r[0].Status, r[1].Status) >= 500 }

// controls sends every operation as an owner with their own things. Where that
// fails, a refusal of others would prove nothing.
func (e *engine) controls() []job {
	var jobs []job
	for _, op := range e.ops {
		jobs = append(jobs, func(ctx context.Context, p *pair) error {
			why, works, hopeless := "", false, false
			for _, set := range e.cfg.Targets {
				cs, missing := e.cases(p, op, set, "")
				if len(cs) == 0 {
					why = "no sample for {" + missing + "}"
					continue
				}
				if err := e.reset(ctx, p); err != nil {
					return err
				}
				var r [2]target.Reply
				for _, c := range cs { // a fixed value may fit only some things
					var err error
					ask := e.sure
					if hopeless { // it failed from a fresh start already
						ask = e.both
					}
					if r, err = ask(ctx, p, e.cfg.Owner(set), op, c); err != nil {
						return err
					}
					if r[0].OK() && r[1].OK() {
						break
					}
					hopeless = true
				}
				if r[0].OK() && r[1].OK() {
					e.noteHeaders(opName(op), r[0].Header, r[1].Header)
					if op.Method == "GET" {
						e.noteSeen(op, set, r)
					}
					works = true
					if op.Method != "GET" {
						break
					}
					continue
				}
				why = fmt.Sprintf("the owner gets %d from the old and %d from the new version", r[0].Status, r[1].Status)
			}
			e.mu.Lock()
			defer e.mu.Unlock()
			e.works[opName(op)], e.why[opName(op)] = works, why
			return nil
		})
	}
	return jobs
}

// proveLogins looks for a request of each person that works for them and not
// for a visitor. Without one, a login that does not work would go unnoticed.
func (e *engine) proveLogins(ctx context.Context, p *pair) error {
	if err := e.reset(ctx, p); err != nil {
		return err
	}
	for _, who := range e.people[1:] {
		for _, op := range e.common {
			if works, known := e.works[opName(op)]; op.Method != "GET" || known && !works || e.own(who) == "" {
				continue
			}
			cs, _ := e.cases(p, op, e.own(who), "")
			if len(cs) == 0 {
				continue
			}
			in, err := e.sure(ctx, p, who, op, cs[0])
			if err != nil {
				return err
			}
			out, err := e.both(ctx, p, config.Nobody, op, cs[0])
			if err != nil {
				return err
			}
			if !in[0].OK() || !in[1].OK() {
				continue
			}
			if refused(out[0].Status) && refused(out[1].Status) {
				e.proof[who] = proof{op: op}
				break
			}
			if e.sees(who, in[0]) && e.sees(who, in[1]) && !e.sees(who, out[0]) && !e.sees(who, out[1]) {
				e.proof[who] = proof{op, true}
				break
			}
		}
		if _, ok := e.proof[who]; !ok {
			e.res.Unproven = append(e.res.Unproven, who)
		}
	}
	return nil
}

// stillIn makes sure that nobody was logged out on the way. Everything would
// have been refused since then, which looks like closed doors.
// It also makes sure that the sample data still comes back.
func (e *engine) stillIn(ctx context.Context, p *pair) error {
	if err := e.reset(ctx, p); err != nil {
		return err
	}
	for _, who := range e.people {
		in, r, err := e.loggedIn(ctx, p, who)
		if err != nil {
			return err
		}
		if !in {
			return fmt.Errorf("at the end, the login of %s did not work any more (%d from the old and %d from the new version), so this comparison is worth nothing; do logins of this program end after a short time?", who, r[0].Status, r[1].Status)
		}
	}
	return e.unchanged(ctx, p)
}

// loggedIn repeats the request that needs the login of a person. It is true if
// there is none.
func (e *engine) loggedIn(ctx context.Context, p *pair, who string) (in bool, r [2]target.Reply, err error) {
	x, ok := e.proof[who]
	if !ok {
		return true, r, nil
	}
	cs, _ := e.cases(p, x.op, e.own(who), "")
	if r, err = e.both(ctx, p, who, x.op, cs[0]); err != nil {
		return false, r, err
	}
	return r[0].OK() && r[1].OK() && (!x.text || e.sees(who, r[0]) && e.sees(who, r[1])), r, nil
}

// sees tells whether an answer holds a planted text of this person.
func (e *engine) sees(who string, r target.Reply) bool {
	for _, m := range target.Marker.FindAllStringSubmatch(string(r.Body), -1) {
		if e.cfg.Owner(strings.ToLower(m[1])) == who {
			return true
		}
	}
	return false
}

// unchanged makes sure that a fresh start really brings the sample data back.
// Things that stay deleted are refused to everybody, which looks like closed
// doors.
func (e *engine) unchanged(ctx context.Context, p *pair) error {
	n, r, err := e.missing(ctx, p, e.sure)
	if n != "" && err == nil {
		err = fmt.Errorf("the sample data did not come back after a restart: %s worked for the owner before, and now it gives %d from the old and %d from the new version, or its texts are gone; does the program store everything in {dir}? If not, it needs save and restore commands", n, r[0].Status, r[1].Status)
	}
	return err
}

// harmless finds out whether reading alone took something away from its owner,
// as GET /notes/5/archive may do. The others would no longer find it.
func (e *engine) harmless(ctx context.Context, pairs []*pair) error {
	for _, p := range pairs {
		if n, _, err := e.missing(ctx, p, e.both); err != nil {
			return err
		} else if n != "" {
			e.mu.Lock()
			e.careful = true
			e.mu.Unlock()
		}
	}
	return nil
}

// findHarmful tries every address that can be read alone, from a fresh start.
func (e *engine) findHarmful(ctx context.Context, p *pair) error {
	for _, op := range e.ops {
		if op.Method != "GET" || !e.works[opName(op)] {
			continue
		}
		p.dirty = true
		if err := e.reset(ctx, p); err != nil {
			return err
		}
		for _, set := range e.cfg.Targets {
			cs, _ := e.cases(p, op, set, "")
			for _, c := range cs {
				if _, err := e.both(ctx, p, e.cfg.Owner(set), op, c); err != nil {
					return err
				}
			}
		}
		n, _, err := e.missing(ctx, p, e.both)
		if err != nil {
			return err
		}
		e.harmful[opName(op)] = n != ""
	}
	return nil
}

// missing names the first thing that its owner could read before and can't now.
func (e *engine) missing(ctx context.Context, p *pair, ask func(context.Context, *pair, string, spec.Op, call) ([2]target.Reply, error)) (string, [2]target.Reply, error) {
	for _, n := range slices.Sorted(maps.Keys(e.shown)) {
		x := e.shown[n]
		who := e.cfg.Owner(x.set)
		cs, _ := e.cases(p, x.op, x.set, "")
		same := false
		var r [2]target.Reply
		for try := 0; try < 3 && !same; try++ {
			time.Sleep(time.Duration(try) * 200 * time.Millisecond) // a search may lag behind
			for _, c := range cs {
				var err error
				if r, err = ask(ctx, p, who, x.op, c); err != nil {
					return "", r, err
				}
				if r[0].OK() && r[1].OK() {
					break
				}
			}
			same = r[0].OK() && r[1].OK() && (!x.texts[0] || e.sees(who, r[0])) && (!x.texts[1] || e.sees(who, r[1]))
		}
		if !same {
			return n, r, nil
		}
	}
	return "", [2]target.Reply{}, nil
}

func (e *engine) noteSeen(op spec.Op, set string, r [2]target.Reply) {
	e.mu.Lock()
	defer e.mu.Unlock()
	who := e.cfg.Owner(set)
	e.shown[opName(op)+" of "+set] = shown{op, set, [2]bool{e.sees(who, r[0]), e.sees(who, r[1])}}
	for i := range r {
		for _, m := range target.Marker.FindAllString(string(r[i].Body), -1) {
			e.seen[i][strings.ToLower(m)] = true
		}
	}
}

// aims lists the foreign sets that a person is tried on.
func (e *engine) aims(who string) []string {
	var out []string
	for _, t := range e.cfg.Targets {
		if e.cfg.Owner(t) != who {
			out = append(out, t)
		}
	}
	return out
}

// own is the set that a person uses for the things that are theirs.
func (e *engine) own(who string) string {
	for _, s := range e.cfg.Sets.Keys {
		if e.cfg.Owner(s) == who {
			return s
		}
	}
	return ""
}

func (e *engine) readJobs() []job {
	var jobs []job
	e.reads = nil
	for _, op := range e.ops {
		if op.Method == "GET" && e.works[opName(op)] && !e.harmful[opName(op)] {
			e.reads = append(e.reads, op)
		}
	}
	for _, who := range e.people {
		e.visible[who] = map[string]bool{}
		for _, op := range e.ops {
			if op.Method != "GET" {
				continue
			}
			jobs = append(jobs, func(ctx context.Context, p *pair) error {
				if p.dirty && p.used && !e.careful { // the only moment to see what reading did
					if err := e.harmless(ctx, []*pair{p}); err != nil {
						return err
					}
				}
				if err := e.reset(ctx, p); err != nil {
					return err
				}
				for _, c := range e.all(p, op, who) {
					if err := e.reset(ctx, p); err != nil { // only if reading changes things
						return err
					}
					r, err := e.both(ctx, p, who, op, c)
					if err != nil {
						return err
					}
					e.judgeRead(p, who, op, c, r)
				}
				// Reading an address can end the login as well.
				in, _, err := e.loggedIn(ctx, p, who)
				if !in {
					p.dirty = true
				}
				return err
			})
		}
	}
	return jobs
}

// all is every case of an operation for a person, each request once.
func (e *engine) all(p *pair, op spec.Op, who string) []call {
	var out []call
	seen := map[string]bool{}
	for _, t := range e.aims(who) {
		// Whoever was invited to one set may reach another one through it.
		from := []string{e.own(who)}
		if who != config.Nobody {
			for _, o := range e.aims(who) {
				if o != t {
					from = append(from, o)
				}
			}
		}
		for _, own := range from {
			cs, _ := e.cases(p, op, own, t)
			for _, c := range cs {
				k := c.path[0] + "\n" + whole(c.rec[0])
				if !seen[k] {
					seen[k] = true
					c.nth = len(out)
					out = append(out, c)
				}
			}
		}
	}
	return out
}

func refused(status int) bool { return status == 401 || status == 403 || status == 404 }

func (e *engine) judgeRead(p *pair, who string, op spec.Op, c call, r [2]target.Reply) {
	var saw [2]map[string]bool
	for i := range r {
		saw[i] = map[string]bool{}
		if r[i].OK() {
			saw[i] = e.foreign(p, i, who, c, r[i])
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	maps.Copy(e.visible[who], saw[0])
	f := e.finding(Read, who, op, c, r)
	for n := range saw[1] {
		if !saw[0][n] {
			f.Shows = append(f.Shows, n)
		}
	}
	slices.Sort(f.Shows)
	switch {
	case !r[1].OK():
		return
	case len(f.Shows) > 0:
	case refused(r[0].Status) && !empty(r[1].Body):
		f.Note = "the answer holds none of the planted texts"
	case r[0].Status >= 300 && r[0].Status < 400 && !empty(r[1].Body):
		f.Note = "the old version redirected this request"
	default:
		return
	}
	e.candidate = append(e.candidate, f)
}

func empty(b []byte) bool {
	switch strings.Join(strings.Fields(string(b)), "") {
	case "", "[]", "{}", "null":
		return true
	}
	return false
}

func (e *engine) finding(kind, who string, op spec.Op, c call, r [2]target.Reply) Finding {
	return Finding{Kind: kind, Who: who, Do: opName(op), With: c.with, URL: op.Method + " " + c.path[1], Body: short(c.rec[1]), Old: r[0].Status, New: r[1].Status, nth: c.nth}
}

// foreign names the data of others in the answer to a call.
func (e *engine) foreign(p *pair, i int, who string, c call, r target.Reply) map[string]bool {
	out := map[string]bool{}
	sent := strings.ToLower(c.path[i] + whole(c.rec[i]))
	s := string(r.Body) + "\n" + r.Header.Get("Location")
	for _, m := range target.Marker.FindAllStringSubmatch(s, -1) {
		low := strings.ToLower(m[0])
		set := strings.ToLower(m[1])
		if e.cfg.Owner(set) == who || strings.Contains(sent, low) { // an echo tells nothing new
			continue
		}
		if t, ok := p.sides()[i].Texts[low]; ok {
			out[t.Set+": "+t.Name+" ("+low+")"] = true
		} else {
			out[set+": "+low] = true
		}
	}
	for v, t := range p.secrets[i] {
		if e.cfg.Owner(t.Set) != who && strings.Contains(s, v) && !strings.Contains(sent, strings.ToLower(v)) {
			out[t.Set+": random value from "+t.Name] = true
		}
	}
	return out
}

func (e *engine) writeJobs() []job {
	var jobs []job
	for _, op := range e.ops {
		if op.Method == "GET" {
			continue
		}
		for _, who := range e.people {
			jobs = append(jobs, func(ctx context.Context, p *pair) error {
				for _, c := range e.all(p, op, who) {
					f, err := e.tryWrite(ctx, p, who, op, c)
					if err != nil {
						return err
					}
					if f != nil {
						e.mu.Lock()
						e.candidate = append(e.candidate, *f)
						e.mu.Unlock()
					}
				}
				return nil
			})
		}
	}
	return jobs
}

func (e *engine) tryWrite(ctx context.Context, p *pair, who string, op spec.Op, c call) (*Finding, error) {
	if err := e.reset(ctx, p); err != nil {
		return nil, err
	}
	r, err := e.both(ctx, p, who, op, c)
	if err != nil {
		return nil, err
	}
	f := e.finding(Write, who, op, c, r)
	if !r[1].OK() {
		if refused(r[0].Status) && slices.Contains([]int{400, 409, 412, 422}, r[1].Status) {
			f.Note = "the new version no longer refuses this person, it only calls the request wrong: " + clip(r[1].Body)
			return &f, nil
		}
		if refused(r[0].Status) && r[1].Status >= 500 {
			f.Note = "the new version no longer refuses this person, it fails with an error of its own"
			return &f, nil
		}
		return nil, nil
	}
	saw := [2]map[string]bool{{}, e.foreign(p, 1, who, c, r[1])}
	if r[0].OK() {
		saw[0] = e.foreign(p, 0, who, c, r[0])
	}
	for n := range saw[1] {
		if !saw[0][n] {
			f.Shows = append(f.Shows, n)
		}
	}
	slices.Sort(f.Shows)
	if !r[0].OK() {
		if !refused(r[0].Status) {
			f.Note = "the old version did not say no, it called the request wrong: " + clip(r[0].Body)
		}
		return &f, nil
	}
	if c.id {
		changed, err := e.effect(ctx, p, c.set, op, func() error {
			if err := e.reset(ctx, p); err != nil {
				return err
			}
			_, err := e.both(ctx, p, who, op, c)
			return err
		})
		if err != nil {
			return nil, err
		}
		if len(changed) > 0 {
			f.Kind, f.Change = Effect, changed
			return &f, nil
		}
	}
	if len(f.Shows) > 0 {
		f.Kind = Read
		return &f, nil
	}
	return nil, nil
}

func clip(b []byte) string { return strings.TrimSpace(string(b[:min(len(b), 160)])) }

// confirmJobs repeats every finding from a fresh start.
func (e *engine) confirmJobs() []job {
	found := e.candidate
	e.candidate = nil
	byName := map[string]spec.Op{}
	for _, o := range e.ops {
		byName[opName(o)] = o
	}
	var jobs []job
	for _, f := range found {
		op := byName[f.Do]
		jobs = append(jobs, func(ctx context.Context, p *pair) error {
			if all := e.all(p, op, f.Who); f.nth < len(all) {
				c := all[f.nth]
				again := false
				if op.Method == "GET" {
					p.dirty = true
					if err := e.reset(ctx, p); err != nil {
						return err
					}
					r, err := e.both(ctx, p, f.Who, op, c)
					if err != nil {
						return err
					}
					if r[1].OK() && r[0].Status == f.Old {
						if len(f.Shows) == 0 {
							again = !empty(r[1].Body)
						} else {
							a, b := e.foreign(p, 0, f.Who, c, r[0]), e.foreign(p, 1, f.Who, c, r[1])
							f.Shows = slices.DeleteFunc(slices.Clone(f.Shows), func(n string) bool { return !b[n] || a[n] && r[0].OK() })
							again = len(f.Shows) > 0
						}
					}
				} else {
					g, err := e.tryWrite(ctx, p, f.Who, op, c)
					if err != nil {
						return err
					}
					again = g != nil && g.Kind == f.Kind
				}
				e.settle(f, again)
				return nil
			}
			e.settle(f, false)
			return nil
		})
	}
	return jobs
}

// settle sorts a repeated finding into opened, unclear or accepted.
func (e *engine) settle(f Finding, again bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	known := e.visible[f.Who]
	seen := len(f.Shows) > 0 && !slices.ContainsFunc(f.Shows, func(n string) bool { return !known[n] })
	switch {
	case !again:
		f.Note = "it happened once and not again when repeated"
	case f.Kind == Write && refused(f.Old) && f.New < 300, f.Kind == Effect:
		e.open(f)
		return
	case f.Kind == Read && seen:
		f.Note = "the old version shows this person the same data at another address"
	case f.Kind == Read:
		e.open(f)
		return
	}
	e.res.Unclear = append(e.res.Unclear, f)
}

func (e *engine) open(f Finding) {
	m, path, _ := strings.Cut(f.Do, " ")
	for _, a := range e.cfg.Accept {
		if config.Match(a.Do, m, path) && (len(a.Who) == 0 || slices.Contains(a.Who, f.Who)) {
			f.Reason = a.Reason
			e.res.Accepted = append(e.res.Accepted, f)
			return
		}
	}
	e.res.Opened = append(e.res.Opened, f)
}

func (e *engine) finish() {
	for _, op := range e.ops {
		n := opName(op)
		if e.works[n] {
			e.res.Tested = append(e.res.Tested, n)
		} else {
			e.res.Untested = append(e.res.Untested, Untested{n, e.why[n]})
		}
	}
	for _, l := range [][]Finding{e.res.Opened, e.res.Unclear, e.res.Accepted} {
		slices.SortStableFunc(l, func(a, b Finding) int {
			return cmp.Or(cmp.Compare(a.Do, b.Do), cmp.Compare(slices.Index(e.people, a.Who), slices.Index(e.people, b.Who)), cmp.Compare(a.With, b.With), cmp.Compare(a.URL, b.URL))
		})
	}
}

var moment = regexp.MustCompile(`\d{4}-\d\d-\d\d[T ][\d:.]+(Z|[+-]\d\d:?\d\d)?`)
