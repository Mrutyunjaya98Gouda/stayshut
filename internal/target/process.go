// Package target starts one version of the program under test on this machine,
// fills it with sample data and puts it back to that state between tests.
package target

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Mrutyunjaya98Gouda/stayshut/internal/config"
)

const (
	startTimeout = 60 * time.Second
	stopTimeout  = 10 * time.Second
	hookTimeout  = time.Minute // for the stop command
)

// Process is a started version. Its whole state must be in dir/live, or the
// configuration must say how to save and restore it.
type Process struct {
	prog  config.Program
	env   map[string]string
	pass  []string
	ready string
	cwd   string
	dir   string
	port  int
	usual time.Duration // how long the first start took
	cmd   *exec.Cmd
	done  chan struct{}
	out   tail
}

// tail keeps the end of what a program prints, to explain a failed start.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > 4096 {
		t.b = bytes.Clone(t.b[len(t.b)-4096:])
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.b))
}

func newProcess(c *config.Config, p config.Program, dir string) (*Process, error) {
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	env := map[string]string{}
	for _, m := range []map[string]string{c.Env, p.Env} {
		for k, v := range m {
			env[k] = v
		}
	}
	ready := c.Ready
	if ready == "" {
		ready = "/"
	}
	return &Process{prog: p, env: env, pass: c.Pass, ready: ready, cwd: c.Dir, dir: dir, port: port}, os.MkdirAll(filepath.Join(dir, "live"), 0o700)
}

var ports struct {
	sync.Mutex
	taken map[int]bool
}

// freePort finds a port below those that the system hands out by itself. One
// of those could be taken by another program while ours is being restarted.
func freePort() (int, error) {
	const from, to = 15000, 32000
	ports.Lock()
	defer ports.Unlock()
	for range 200 {
		n := from + rand.IntN(to-from) //nolint:gosec // no secret
		if ports.taken[n] {
			continue
		}
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(n))
		if err != nil {
			continue
		}
		if ports.taken == nil {
			ports.taken = map[int]bool{}
		}
		ports.taken[n] = true
		return n, l.Close()
	}
	return 0, errors.New("no free port between 15000 and 32000")
}

// dial connects to the program, whatever the address says.
func (p *Process) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "tcp", "127.0.0.1:"+strconv.Itoa(p.port))
}

func (p *Process) fill(s string) string {
	return strings.NewReplacer("{port}", strconv.Itoa(p.port), "{dir}", filepath.Join(p.dir, "live"), "{saved}", filepath.Join(p.dir, "saved")).Replace(s)
}

func (p *Process) command(argv []string) *exec.Cmd {
	a := make([]string, len(argv))
	for i, s := range argv {
		a[i] = p.fill(s)
	}
	c := exec.Command(a[0], a[1:]...) //nolint:gosec // the person's own configuration names the command
	c.Dir = p.cwd
	// Not the whole environment: it may name a real database.
	for _, k := range slices.Concat([]string{"PATH", "HOME", "USER", "LANG", "TMPDIR"}, p.pass) {
		if v, ok := os.LookupEnv(k); ok {
			c.Env = append(c.Env, k+"="+v)
		}
	}
	for k, v := range p.env {
		c.Env = append(c.Env, k+"="+p.fill(v))
	}
	c.SysProcAttr = child()
	c.WaitDelay = time.Second // something it started may keep its output open
	return c
}

func (p *Process) hook(ctx context.Context, argv []string) error {
	if len(argv) == 0 {
		return nil
	}
	c := p.command(argv)
	var out tail
	c.Stdout, c.Stderr = &out, &out
	if err := c.Start(); err != nil {
		return err
	}
	defer context.AfterFunc(ctx, func() { _ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL) })()
	if err := c.Wait(); err != nil {
		return fmt.Errorf("%s: %w: %s", argv[0], err, out.String())
	}
	return nil
}

func (p *Process) start(ctx context.Context, limit time.Duration) error {
	began := time.Now()
	c := p.command(p.prog.Start)
	c.Stdout, c.Stderr = &p.out, &p.out
	if err := c.Start(); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() { _ = c.Wait(); close(done) }()
	p.cmd, p.done = c, done
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	h := &http.Client{Transport: &http.Transport{DialContext: p.dial}, Timeout: 5 * time.Second, CheckRedirect: noRedirect}
	defer h.CloseIdleConnections()
	for {
		r, err := h.Get(fmt.Sprintf("http://127.0.0.1:%d%s", p.port, p.ready))
		if err == nil {
			_ = r.Body.Close()
			if r.StatusCode < 500 {
				if p.usual == 0 {
					p.usual = time.Since(began)
				}
				return nil
			}
		}
		select {
		case <-done:
			return fmt.Errorf("%s ended before it answered: %s", p.prog.Start[0], p.out.String())
		case <-ctx.Done():
			return fmt.Errorf("%s did not answer on %s: %s", p.prog.Start[0], p.ready, p.out.String())
		case <-time.After(15 * time.Millisecond):
		}
	}
}

// stop ends the program and everything it started. With hurry it gets no
// chance to finish, which is right when its state is thrown away anyway.
func (p *Process) stop(ctx context.Context, hurry bool) error {
	if p.cmd == nil {
		return nil
	}
	limited, cancel := context.WithTimeout(ctx, hookTimeout)
	err := p.hook(limited, p.prog.Stop)
	cancel()
	if !hurry {
		_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGTERM)
		select {
		case <-p.done:
		case <-time.After(stopTimeout):
		}
	}
	_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
	<-p.done
	p.cmd = nil
	return errors.Join(err, p.gone())
}

var errAlive = errors.New("something that the program started still answers after it was ended")

// gone makes sure that nothing answers any more. Otherwise all later requests
// would go to a program that still has the changed data.
func (p *Process) gone() error {
	at := "127.0.0.1:" + strconv.Itoa(p.port)
	for range 100 {
		c, err := net.DialTimeout("tcp", at, time.Second)
		if err != nil {
			return nil
		}
		_ = c.Close()
		time.Sleep(20 * time.Millisecond)
	}
	return fmt.Errorf("%w: %s, port %d; let it run in the foreground, or name a stop command", errAlive, p.prog.Start[0], p.port)
}

func (p *Process) save(ctx context.Context) error {
	if err := p.stop(ctx, false); err != nil {
		return err
	}
	if err := copyDir(filepath.Join(p.dir, "live"), filepath.Join(p.dir, "saved")); err != nil {
		return err
	}
	return p.hook(ctx, p.prog.Save)
}

// restore starts the program with the saved state. Among hundreds of starts of
// a real program one may fail or hang, so it gets a second chance.
func (p *Process) restore(ctx context.Context) error {
	err := p.fresh(ctx, min(startTimeout, 5*time.Second+10*p.usual))
	if err != nil && ctx.Err() == nil && !errors.Is(err, errAlive) {
		if again := p.fresh(ctx, startTimeout); again != nil {
			return errors.Join(err, again)
		}
		return nil
	}
	return err
}

func (p *Process) fresh(ctx context.Context, limit time.Duration) error {
	if err := p.stop(ctx, true); err != nil {
		return err
	}
	live := filepath.Join(p.dir, "live")
	if err := os.RemoveAll(live); err != nil {
		return err
	}
	if err := copyDir(filepath.Join(p.dir, "saved"), live); err != nil {
		return err
	}
	if err := p.hook(ctx, p.prog.Restore); err != nil {
		return err
	}
	return p.start(ctx, limit)
}

func copyDir(from, to string) error {
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		dst := filepath.Join(to, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(dst, info.Mode().Perm()|0o700)
		case info.Mode()&fs.ModeSymlink != 0:
			l, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(l, dst)
		case info.Mode().IsRegular():
			b, err := os.ReadFile(path) //nolint:gosec // our own temporary folder
			if err != nil {
				return err
			}
			return os.WriteFile(dst, b, info.Mode().Perm())
		case info.Mode()&fs.ModeSocket != 0:
			return nil // a socket is made anew at the start
		}
		return errors.New("cannot copy " + path)
	})
}
