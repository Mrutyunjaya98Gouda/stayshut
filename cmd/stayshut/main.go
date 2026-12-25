// StayShut runs the old and the new version of a web program side by side and
// reports what the new one allows and the old one refused.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"

	_ "embed"

	"github.com/Mrutyunjaya98Gouda/stayshut/internal/config"
	"github.com/Mrutyunjaya98Gouda/stayshut/internal/demo"
	"github.com/Mrutyunjaya98Gouda/stayshut/internal/engine"
	"github.com/Mrutyunjaya98Gouda/stayshut/internal/report"
)

var version = "0.1.0-dev"

//go:embed starter.yaml
var starter []byte

const usage = `StayShut: did this change open a door?

  stayshut init              write a starter stayshut.yaml
  stayshut check             start both versions, create the sample data, show what can be tested
  stayshut run               compare the two versions
  stayshut demo [DOOR...]    try it on a built-in notes server, with these doors opened
  stayshut version

Options for check and run:
  --config FILE    default stayshut.yaml
  --workers N      copies of the two versions at the same time (default: half the processors, at most 4)
  --only PATTERN   only these operations, such as "* /notes/*"; can be repeated
  --all            list every operation that was not tested
  --json FILE      write the full result ("-" for the screen)
  --sarif FILE     write the result for a code host

Exit codes: 0 no opened door found, 1 at least one opened, 2 it could not be tested.
Both versions run on this computer only, with made-up data.
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, out, errOut io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintln(errOut, "stayshut:", err)
		return 2
	}
	if len(args) == 0 {
		fmt.Fprint(errOut, usage)
		return 2
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(out, usage)
		return 0
	case "version", "--version":
		fmt.Fprintln(out, "stayshut", ownVersion())
		return 0
	case "init":
		f, err := os.OpenFile("stayshut.yaml", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // a normal project file
		if err != nil {
			return fail(err)
		}
		if _, err := f.Write(starter); err != nil {
			return fail(errors.Join(err, f.Close()))
		}
		if err := f.Close(); err != nil {
			return fail(err)
		}
		fmt.Fprintln(out, "Wrote stayshut.yaml. Fill it in, then run: stayshut check")
		return 0
	case "demo-server":
		if len(args) < 3 {
			return fail(errors.New("demo-server is only for the demo"))
		}
		return fail(demo.Serve(ctx, args[1], args[2], strings.Split(strings.Join(args[3:], ","), ",")))
	case "demo":
		return runDemo(ctx, args[1:], out, fail)
	case "run", "check":
	default:
		return fail(fmt.Errorf("unknown command %q, see: stayshut help", args[0]))
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(errOut)
	fs.Usage = func() { fmt.Fprint(errOut, usage) }
	file := fs.String("config", "stayshut.yaml", "")
	workers := fs.Int("workers", min(4, max(1, runtime.NumCPU()/2)), "")
	all := fs.Bool("all", false, "")
	jsonTo := fs.String("json", "", "")
	sarifTo := fs.String("sarif", "", "")
	var only []string
	fs.Func("only", "", func(s string) error { only = append(only, s); return nil })
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		return fail(fmt.Errorf("unexpected %q", fs.Arg(0)))
	}
	if *workers < 1 || *workers > 32 {
		return fail(errors.New("--workers must be 1 to 32"))
	}
	c, err := config.Load(*file)
	if err != nil {
		return fail(err)
	}
	r, err := engine.Run(ctx, c, engine.Options{Workers: *workers, OnlyCheck: args[0] == "check", Only: only, Log: func(s string) { fmt.Fprintln(errOut, "stayshut:", s) }})
	if err != nil {
		return fail(err)
	}
	if args[0] == "check" {
		if err := report.Check(out, r); err != nil {
			return fail(err)
		}
	} else if *jsonTo != "-" {
		if err := report.Text(out, r, *all); err != nil {
			return fail(err)
		}
	}
	for _, x := range []struct {
		to    string
		write func(io.Writer) error
	}{
		{*jsonTo, func(w io.Writer) error { return report.JSON(w, r) }},
		{*sarifTo, func(w io.Writer) error { return report.SARIF(w, r, ownVersion(), filepath.ToSlash(*file)) }},
	} {
		if err := save(x.to, out, x.write); err != nil {
			return fail(err)
		}
	}
	switch {
	case len(r.Tested) == 0:
		return fail(errors.New("no operation works for its owner, so nothing was tested; see: stayshut check"))
	case len(r.Opened) > 0 && args[0] == "run": // a check only lists what can be tested
		return 1
	}
	return 0
}

func runDemo(ctx context.Context, doors []string, out io.Writer, fail func(error) int) int {
	if len(doors) == 0 {
		doors = []string{"parent", "key", "delete"}
	}
	fmt.Fprintln(out, "The new version of a small notes server has these doors opened:")
	for _, d := range doors {
		what, ok := demo.Flaws[d]
		if !ok {
			return fail(fmt.Errorf("unknown door %q, there are: %s", d, strings.Join(slices.Sorted(maps.Keys(demo.Flaws)), ", ")))
		}
		fmt.Fprintf(out, "     %s: %s\n", d, what)
	}
	fmt.Fprintln(out)
	self, err := os.Executable()
	if err != nil {
		return fail(err)
	}
	c, err := config.Parse(demo.Config)
	if err != nil {
		return fail(err)
	}
	c.Old.Env = map[string]string{"STAYSHUT": self}
	c.New.Env = map[string]string{"STAYSHUT": self, "STAYSHUT_FLAWS": strings.Join(doors, ",")}
	r, err := engine.Run(ctx, c, engine.Options{Workers: 2})
	if err != nil {
		return fail(err)
	}
	if err := report.Text(out, r, false); err != nil {
		return fail(err)
	}
	if len(r.Opened) > 0 {
		return 1
	}
	return 0
}

func save(to string, out io.Writer, write func(io.Writer) error) error {
	switch to {
	case "":
		return nil
	case "-":
		return write(out)
	}
	f, err := os.Create(to) //nolint:gosec // named by the person
	if err != nil {
		return err
	}
	return errors.Join(write(f), f.Close())
}

func ownVersion() string {
	if b, ok := debug.ReadBuildInfo(); ok && version == "0.1.0-dev" && b.Main.Version != "" && b.Main.Version != "(devel)" {
		return b.Main.Version
	}
	return version
}
