package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mrutyunjaya98Gouda/stayshut/internal/config"
	"github.com/Mrutyunjaya98Gouda/stayshut/internal/demo"
	"github.com/Mrutyunjaya98Gouda/stayshut/internal/target"
)

// The test program is also the program under test: STAYSHUT names it, and the
// demo configuration starts "$STAYSHUT demo-server PORT DIR FLAWS".
func TestMain(m *testing.M) {
	if len(os.Args) > 3 && os.Args[1] == "demo-server" {
		if err := demo.Serve(context.Background(), os.Args[2], os.Args[3], strings.Split(strings.Join(os.Args[4:], ","), ",")); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	if len(os.Args) > 3 && os.Args[1] == "quirk-server" {
		if err := serveQuirks(os.Args[2], os.Args[3], strings.Split(strings.Join(os.Args[4:], ","), ",")); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	os.Exit(m.Run())
}

func compare(t *testing.T, change func(*config.Config), old, fresh string) *Result {
	t.Helper()
	c, err := config.Parse(demo.Config)
	if err != nil {
		t.Fatal(err)
	}
	c.Old.Start[2] = `exec "$STAYSHUT" demo-server "$1" "$2" "$STAYSHUT_FLAWS"`
	c.Old.Env = map[string]string{"STAYSHUT": os.Args[0], "STAYSHUT_FLAWS": old}
	c.New.Env = map[string]string{"STAYSHUT": os.Args[0], "STAYSHUT_FLAWS": fresh}
	if change != nil {
		change(c)
	}
	r, err := Run(context.Background(), c, Options{Workers: 1, Temp: t.TempDir(), Log: func(s string) { t.Log(s) }})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// sums gives "kind who operation" for every finding, once.
func sums(l []Finding) []string {
	var out []string
	for _, f := range l {
		if s := f.Kind + " " + f.Who + " " + f.Do; !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	slices.Sort(out)
	return out
}

func dump(t *testing.T, r *Result) {
	t.Helper()
	b, _ := json.MarshalIndent(r, "", " ")
	t.Log(string(b))
}

func TestEveryDoor(t *testing.T) {
	const comment = "/notes/{note}/comments/{comment}"
	for flaw, want := range map[string][]string{
		"anonymous": {"read nobody GET /notes/{note}", "read nobody GET " + comment, "read rita GET " + comment, "read rita GET /notes/{note}", "read stan GET " + comment, "read stan GET /notes/{note}", "write rita POST /notes/{note}/comments", "write stan POST /notes/{note}/comments"},
		"list":      {"read rita GET /notes", "read stan GET /notes"},
		"parent":    {"read rita GET " + comment, "read stan GET " + comment},
		"move":      {"write rita PUT /notes/{note}", "write stan PUT /notes/{note}"},
		"delete":    {"write rita DELETE /notes/{note}", "write stan DELETE /notes/{note}"},
		"key":       {"read rita GET /notes", "read rita GET /notes/{note}"},
		"rename":    {"effect rita PUT " + comment, "effect stan PUT " + comment},
		"header":    {"header everyone HEADER /X-Content-Type-Options"},
		"cookie":    {"header everyone HEADER /Set-Cookie"},
		"origin":    {"header everyone HEADER /Access-Control-Allow-Origin"},
	} {
		t.Run(flaw, func(t *testing.T) {
			t.Parallel()
			r := compare(t, nil, "", flaw)
			slices.Sort(want)
			if got := sums(r.Opened); !slices.Equal(got, want) {
				dump(t, r)
				t.Errorf("opened\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

// A closed door is no finding, and neither is no change at all, even in a
// program that is full of holes.
func TestSilence(t *testing.T) {
	const holes = "parent,move,delete,key,rename,list,origin"
	for _, x := range [][2]string{{"", ""}, {holes, holes}, {holes, ""}, {"header,cookie,anonymous", ""}} {
		t.Run(x[0]+" to "+x[1], func(t *testing.T) {
			t.Parallel()
			r := compare(t, nil, x[0], x[1])
			if len(r.Opened)+len(r.Unclear) > 0 {
				dump(t, r)
				t.Error("found something")
			}
			if len(r.Tested) != 11 {
				dump(t, r)
				t.Errorf("tested %d operations", len(r.Tested))
			}
		})
	}
}

func TestUnclear(t *testing.T) {
	t.Parallel()
	r := compare(t, func(c *config.Config) {
		c.Examples = append(c.Examples, config.Step{Do: "PUT /notes/{note}", Body: map[string]any{"title": "", "folder_id": json.Number("0")}})
	}, "", "unvalidated")
	if got := sums(r.Unclear); len(r.Opened) > 0 || !slices.Equal(got, []string{"write rita PUT /notes/{note}", "write stan PUT /notes/{note}"}) {
		dump(t, r)
		t.Error("a request that is only called wrong now was not reported as unclear")
	}
}

func TestAccept(t *testing.T) {
	t.Parallel()
	r := compare(t, func(c *config.Config) {
		c.Accept = []config.Accept{{Do: "DELETE /notes/{any}", Who: []string{"rita"}, Reason: "helpers may delete"}, {Do: "HEADER /Set-Cookie", Reason: "on purpose"}}
	}, "", "delete,cookie")
	if got := sums(r.Opened); !slices.Equal(got, []string{"write stan DELETE /notes/{note}"}) {
		t.Errorf("opened %v", got)
	}
	if got := sums(r.Accepted); len(got) != 2 || r.Accepted[0].Reason == "" {
		t.Errorf("accepted %v", got)
	}
}

// A program that stores its data outside of {dir} needs commands for that.
func TestSaveAndRestore(t *testing.T) {
	t.Parallel()
	ext := t.TempDir()
	r := compare(t, func(c *config.Config) {
		for _, p := range []*config.Program{&c.Old, &c.New} {
			p.Start[2] = `mkdir -p "$EXT/$1" && exec "$STAYSHUT" demo-server "$1" "$EXT/$1" "$STAYSHUT_FLAWS"`
			p.Env["EXT"] = ext
			p.Save = []string{"sh", "-c", `cp "$EXT/$1/notes.json" "$2.json"`, "sh", "{port}", "{saved}"}
			p.Restore = []string{"sh", "-c", `cp "$2.json" "$EXT/$1/notes.json"`, "sh", "{port}", "{saved}"}
		}
	}, "", "delete")
	if got := sums(r.Opened); !slices.Equal(got, []string{"write rita DELETE /notes/{note}", "write stan DELETE /notes/{note}"}) || len(r.Unclear) > 0 {
		dump(t, r)
		t.Errorf("opened %v", got)
	}
}

func TestHelper(t *testing.T) {
	t.Parallel()
	r := compare(t, func(c *config.Config) {
		p := c.People.Map["stan"]
		p.Helper = true
		c.People.Map["stan"] = p
	}, "", "delete")
	if got := sums(r.Opened); !slices.Equal(got, []string{"write rita DELETE /notes/{note}"}) {
		t.Errorf("opened %v", got)
	}
}

func TestCookieLogin(t *testing.T) {
	t.Parallel()
	r := compare(t, func(c *config.Config) {
		for k, p := range c.People.Map {
			p.Token, p.Cookies = "", true
			c.People.Map[k] = p
		}
	}, "", "list")
	if got := sums(r.Opened); len(got) != 2 || len(r.Tested) != 11 {
		t.Errorf("opened %v, tested %d", got, len(r.Tested))
	}
}

func TestOnlyCheck(t *testing.T) {
	c, err := config.Parse(demo.Config)
	if err != nil {
		t.Fatal(err)
	}
	c.Old.Env = map[string]string{"STAYSHUT": os.Args[0]}
	c.New.Env = map[string]string{"STAYSHUT": os.Args[0], "STAYSHUT_FLAWS": "delete"}
	c.Samples = c.Samples[:2] // no comment
	c.Skip = append(c.Skip, "* /folders*")
	r, err := Run(context.Background(), c, Options{Workers: 1, OnlyCheck: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Opened) > 0 || len(r.Untested) != 2 || !strings.Contains(r.Untested[0].Why, "{comment}") || len(r.Skipped) != 4 {
		dump(t, r)
		t.Error("wrong check")
	}
	if !slices.ContainsFunc(r.Unseen, func(s string) bool { return strings.HasPrefix(s, "private: folder.name") }) {
		t.Errorf("the name of the folder is not shown when folders are skipped, but only these are named: %v", r.Unseen)
	}
}

func TestFailures(t *testing.T) {
	for want, change := range map[string]func(*config.Config){
		"no such door": func(c *config.Config) { c.New.Start = []string{"sh", "-c", "echo no such door; exit 3"} },
		"answered 401": func(c *config.Config) {
			p := *c.Everyone.Login
			p.Body = map[string]any{"name": "x", "password": "y"}
			c.Everyone.Login = &p
			for k, v := range c.People.Map {
				v.Login = &p
				c.People.Map[k] = v
			}
		},
		"is not known yet": func(c *config.Config) { c.Samples = c.Samples[1:] },
		"no \"nothing\"":   func(c *config.Config) { c.Samples[0].ID = "nothing" },
		"not skipped":      func(c *config.Config) { c.Skip = []string{"*"} },
		"did not work any more": func(c *config.Config) {
			c.New.Env = map[string]string{"STAYSHUT": os.Args[0], "STAYSHUT_FLAWS": demo.Expire}
		},
		"answered 404": func(c *config.Config) { c.API = "/nowhere" },
	} {
		t.Run(want, func(t *testing.T) {
			t.Parallel()
			c, err := config.Parse(demo.Config)
			if err != nil {
				t.Fatal(err)
			}
			c.Old.Env = map[string]string{"STAYSHUT": os.Args[0]}
			c.New.Env = c.Old.Env
			change(c)
			dir := t.TempDir()
			log := func(s string) {
				if strings.HasPrefix(want, "did not work") && strings.HasPrefix(s, "changing") {
					time.Sleep(4 * time.Second) // until the logins have ended, on any machine
				}
			}
			_, err = Run(context.Background(), c, Options{Workers: 2, Temp: dir, Log: log})
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("got %v", err)
			}
			if l, _ := os.ReadDir(dir); len(l) > 0 {
				t.Error("the temporary folder is still there")
			}
		})
	}
}

func TestUnprovenLogin(t *testing.T) {
	t.Parallel()
	r := compare(t, func(c *config.Config) {
		c.Sets.Keys = slices.DeleteFunc(c.Sets.Keys, func(s string) bool { return s == "stan" })
		delete(c.Sets.Map, "stan")
	}, "", "")
	if !slices.Equal(r.Unproven, []string{"stan"}) {
		t.Errorf("unproven: %v", r.Unproven)
	}
}

func TestStop(t *testing.T) {
	c, err := config.Parse(demo.Config)
	if err != nil {
		t.Fatal(err)
	}
	c.Old.Env = map[string]string{"STAYSHUT": os.Args[0]}
	c.New.Env = c.Old.Env
	ctx, cancel := context.WithCancel(context.Background())
	_, err = Run(ctx, c, Options{Workers: 1, Log: func(s string) {
		if strings.HasPrefix(s, "reading") {
			cancel()
		}
	}})
	if err == nil {
		t.Error("it went on")
	}
}

func TestOwnSecrets(t *testing.T) {
	a, b, c, d := target.Text{Set: "a", Name: "key"}, target.Text{Set: "b", Name: "key"}, target.Text{Name: "hash"}, target.Text{Set: "a", Name: "hash"}
	got := ownSecrets([2]map[string]target.Text{
		{"o1": a, "same": b, "o3": c},
		{"n1": a, "same": b, "n3": d},
	})
	if len(got[0]) != 1 || len(got[1]) != 1 || got[0]["o1"] != a || got[1]["n1"] != a {
		t.Errorf("%v", got)
	}
}
