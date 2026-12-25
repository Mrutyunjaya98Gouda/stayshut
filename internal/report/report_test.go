package report

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Mrutyunjaya98Gouda/stayshut/internal/engine"
)

func example() *engine.Result {
	return &engine.Result{
		Opened: []engine.Finding{
			{Kind: engine.Read, Who: "nobody", Do: "GET /notes/{id}", With: "note of private", URL: "GET /notes/1", Old: 401, New: 200, Shows: []string{"a", "b", "c", "d", "e", "f", "g\x1b[2J"}},
			{Kind: engine.Read, Who: "rita", Do: "GET /notes/{id}", With: "note of private", URL: "GET /notes/1", Old: 404, New: 200},
			{Kind: engine.Header, Who: "everyone", Do: "HEADER /X-Frame-Options", With: "GET /notes", Note: "is gone, it was DENY"},
		},
		Unclear:    []engine.Finding{{Kind: engine.Write, Who: "rita", Do: "PUT /notes/{id}", URL: "PUT /notes/1", Body: `{"a":1}`, Old: 403, New: 400, Note: "hm\x1b]0;x\u202e"}},
		Accepted:   []engine.Finding{{Kind: engine.Effect, Who: "rita", Do: "POST /x", Reason: "on purpose", Change: []string{"y"}}},
		Tested:     []string{"GET /notes/{id}"},
		Untested:   []engine.Untested{{Do: "GET /z", Why: "no sample"}},
		OnlyNew:    []string{"GET /new"},
		PeopleUsed: []string{"nobody", "rita"},
		Unproven:   []string{"rita"},
		Unseen:     []string{"private: note.title"},
	}
}

func TestText(t *testing.T) {
	var b bytes.Buffer
	if err := Text(&b, example(), true); err != nil {
		t.Fatal(err)
	}
	s := b.String()
	for _, want := range []string{"nobody, rita can now read", "names: note of private", "and 2 more\n", "and 1 more requests", "X-Frame-Options\n     is gone, it was DENY", "with {\"a\":1}", "accepted: on purpose", "GET /z (no sample)", "GET /new", "login works for: rita", "Result: 2 opened, 1 unclear.", "maybe: rita can now", "but: hm", "never shown"} {
		if !strings.Contains(s, want) {
			t.Errorf("%q is missing in\n%s", want, s)
		}
	}
	if strings.ContainsAny(s, "\x1b\u202e") {
		t.Error("the program under test can steer the terminal")
	}
	b.Reset()
	if err := Text(&b, &engine.Result{}, false); err != nil || !strings.Contains(b.String(), "no proof") {
		t.Errorf("%v %s", err, b.String())
	}
	b.Reset()
	if err := Text(&b, &engine.Result{Unclear: example().Unclear}, false); err != nil || !strings.Contains(b.String(), "but 1 unclear") {
		t.Errorf("%v %s", err, b.String())
	}
	b.Reset()
	if err := Check(&b, example()); err != nil || !strings.Contains(b.String(), "private: note.title") || !strings.Contains(b.String(), "GET /z (no sample)") {
		t.Errorf("%v %s", err, b.String())
	}
}

func TestSARIF(t *testing.T) {
	var b bytes.Buffer
	if err := SARIF(&b, example(), "1", "a/stayshut.yaml"); err != nil {
		t.Fatal(err)
	}
	var x struct {
		Version string
		Runs    []struct {
			Tool struct {
				Driver struct{ Rules []struct{ ID string } }
			}
			Results []struct {
				RuleID, Level string
				Locations     []struct {
					PhysicalLocation struct{ ArtifactLocation struct{ URI string } }
				}
			}
		}
	}
	if err := json.Unmarshal(b.Bytes(), &x); err != nil {
		t.Fatal(err)
	}
	r := x.Runs[0].Results
	if x.Version != "2.1.0" || len(r) != 3 || r[0].Level != "error" || r[2].Level != "note" || r[0].Locations[0].PhysicalLocation.ArtifactLocation.URI != "a/stayshut.yaml" {
		t.Errorf("%+v", x)
	}
	for _, y := range r {
		found := false
		for _, rule := range x.Runs[0].Tool.Driver.Rules {
			found = found || rule.ID == y.RuleID
		}
		if !found {
			t.Errorf("rule %s is not described", y.RuleID)
		}
	}
	b.Reset()
	if err := SARIF(&b, &engine.Result{}, "1", "x"); err != nil || !strings.Contains(b.String(), `"results": []`) {
		t.Error("an empty result needs an empty list, or code hosts refuse the file")
	}
}

func TestJSON(t *testing.T) {
	var b bytes.Buffer
	if err := JSON(&b, example()); err != nil {
		t.Fatal(err)
	}
	var x map[string]any
	if err := json.Unmarshal(b.Bytes(), &x); err != nil || len(x["opened"].([]any)) != 3 {
		t.Errorf("%v %s", err, b.String())
	}
}
