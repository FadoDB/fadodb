package command

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/store"
	"github.com/FadoDB/fadodb/internal/testdef"
)

// outsidePeople are the callers of the story of testdef, as the database
// keeps them.
var outsidePeople = map[string]store.Principal{
	"machine":              {System: []string{store.GroupAdministrators}},
	testdef.OutsideAdmin:   {ID: testdef.OutsideAdmin, Kind: store.ActorPerson, System: []string{store.GroupAdministrators, store.GroupDesigners}},
	testdef.OutsideHandler: {ID: testdef.OutsideHandler, Kind: store.ActorPerson, Groups: []string{testdef.OutsideGroup}},
	testdef.OutsideAgent:   {ID: testdef.OutsideAgent, Kind: store.ActorAgent, Groups: []string{testdef.OutsideDesk}, Outside: true},
}

// outsideStory opens a database and plays the story of testdef in it,
// through the commands.
func outsideStory(t testing.TB) *store.Store {
	t.Helper()
	o := store.Options{Users: true, Now: func() time.Time { return clock }}
	o.Outbox.Manual = true
	s, err := store.Open(filepath.Join(t.TempDir(), "outside.fado"), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	for _, step := range testdef.OutsideStory(clock.Add(time.Hour).Format("2006-01-02 15:04:05")) {
		run(t, s, outsidePeople[step.By], step.Command, step.Object)
	}
	return s
}

// plantedIn are the strings of the company's people a text holds.
func plantedIn(text []byte) []string {
	var held []string
	for _, planted := range testdef.OutsidePlanted {
		if strings.Contains(string(text), planted) {
			held = append(held, planted)
		}
	}
	return held
}

// Every command of the table, asked as a user that talks to people
// outside the company (ADR-0151, item 8). A command the table does not
// open to such a user refuses it, in the words of the list and before
// anything is read, whatever its object; one it opens is answered, and no
// answer holds the id, the name or the address of one of the company's
// people, the group they are in or a note one of them wrote. No command
// is named here for being closed: the table says which are. A command
// that is opened later needs an object in testdef.OutsideSamples, and is
// asked by this test from then on.
func TestEveryCommandAsAnOutsideUser(t *testing.T) {
	s := outsideStory(t)
	ctx := context.Background()
	agent := outsidePeople[testdef.OutsideAgent]
	var answers, holds, wrong []string
	asked := map[string]bool{}
	ask := func(name, object string) {
		cmd, ok := byName[name]
		if !ok {
			t.Fatalf("the samples name %s, which is no command", name)
		}
		asked[name] = true
		answer, err := Exec(ctx, s, agent, name, []byte(object))
		if held := plantedIn(answer); len(held) > 0 {
			holds = append(holds, name+" "+object+" holds "+strings.Join(held, ", "))
		}
		var out struct {
			Error *store.Error `json:"error"`
		}
		_ = json.Unmarshal(answer, &out)
		switch {
		case cmd.Outside && cmd.Stream:
			// Exec answers no stream: it is read below.
		case cmd.Outside && err != nil:
			wrong = append(wrong, name+" "+object+" is open to an outside user and was refused: "+string(answer))
		case cmd.Outside:
		case err == nil:
			answers = append(answers, name+" "+object)
		case out.Error == nil || out.Error.Code != store.CodeForbidden || out.Error.Message != OutsideClosed || out.Error.Hint != "" || out.Error.Path != "":
			wrong = append(wrong, name+" "+object+" is closed to an outside user and was refused otherwise: "+string(answer))
		}
	}
	for _, sample := range testdef.OutsideSamples {
		ask(sample.Command, sample.Object)
	}
	for _, name := range testdef.OutsideTables {
		answer, err := Exec(ctx, s, agent, "table_rows", []byte(`{"table": "`+name+`"}`))
		if held := plantedIn(answer); len(held) > 0 {
			holds = append(holds, "table_rows of "+name+" holds "+strings.Join(held, ", "))
		}
		people := name == "SystemUsers" || name == "SystemGroups"
		if people && (err == nil || Code(err) != store.CodeForbidden) {
			answers = append(answers, "table_rows of "+name)
		}
		if !people && err != nil {
			wrong = append(wrong, "table_rows of "+name+" was refused: "+string(answer))
		}
	}
	for _, c := range Commands() {
		if asked[c.Name] {
			continue
		}
		if c.Outside {
			t.Errorf("%s is open to an outside user and testdef.OutsideSamples has no object to ask it with", c.Name)
			continue
		}
		ask(c.Name, `{}`)
		// And with what it needs, so that it is not the object that was
		// refused.
		members := []string{}
		for _, f := range c.Fields {
			if f.Required {
				members = append(members, `"`+f.Name+`": `+sampleOf(f.Kind))
			}
		}
		if len(members) > 0 {
			ask(c.Name, "{"+strings.Join(members, ", ")+"}")
		}
	}

	// The stream, which Exec does not answer: what the agent hears of the
	// notice as itself.
	for _, sample := range testdef.OutsideSamples {
		if sample.Command != "subscribe" {
			continue
		}
		f, p, opts, err := Subscription(agent, []byte(sample.Object))
		if err != nil {
			t.Fatal(err)
		}
		stream, err := s.Subscribe(ctx, f, append(opts, store.As(p))...)
		if err != nil {
			t.Fatalf("the agent's stream: %v", err)
		}
		// The notice was made and changed by a handler: two events, each
		// given all the time a slow machine needs, and then none, since
		// the comment on it is not told.
		for heard := 0; heard < 3; heard++ {
			limit := time.Minute
			if heard == 2 {
				limit = 300 * time.Millisecond
			}
			wait, cancel := context.WithTimeout(ctx, limit)
			ev, err := stream.Next(wait)
			cancel()
			if heard == 2 {
				if err == nil {
					t.Errorf("the agent's stream told it of a third event of the notice: %+v", ev)
				}
				break
			}
			if err != nil {
				t.Fatalf("the agent's stream told it of %d events of the notice, want 2: %v", heard, err)
			}
			text, _ := Marshal(ev)
			if held := plantedIn(text); len(held) > 0 {
				holds = append(holds, "the stream, "+ev.Kind+" of "+ev.Class+" "+ev.DocID+", holds "+strings.Join(held, ", "))
			}
		}
		stream.Close()
	}

	// What stays: the agent is told what it did itself and for whom, and
	// what the others were, a person, an agent or a service.
	made := toJSON(t, run(t, s, agent, "get", `{"class": "Complaint", "id": "K-10", "for": "C-1042"}`))
	if !strings.Contains(made, `"created_by":"`+testdef.OutsideAgent+`"`) {
		t.Errorf("the agent is not told that it made K-10: %s", made)
	}
	past := toJSON(t, run(t, s, agent, "events", `{"class": "Complaint", "id": "K-1", "for": "C-1042"}`))
	for _, kept := range []string{`"actor_id":"` + testdef.OutsideAgent + `"`, `"actor_for":"` + testdef.OutsideCustomer + `"`, `"actor_kind":"person"`} {
		if !strings.Contains(past, kept) {
			t.Errorf("the events of K-1 do not tell the agent %s: %s", kept, past)
		}
	}
	if strings.Contains(past, `"kind":"commented"`) {
		t.Errorf("the events of K-1 tell the agent of a comment: %s", past)
	}
	if waits := toJSON(t, run(t, s, agent, "waiting", `{}`)); !strings.Contains(waits, `"id":"N-1"`) {
		t.Errorf("what waits for the agent does not hold the notice: %s", waits)
	}

	sort.Strings(answers)
	for _, line := range answers {
		t.Errorf("ANSWERS, and the table does not open it to an outside user: %s", line)
	}
	for _, line := range holds {
		t.Errorf("HOLDS one of the company's people: %s", line)
	}
	for _, line := range wrong {
		t.Errorf("%s", line)
	}
}

// sampleOf is a value of a kind, for a member a command needs.
func sampleOf(k Kind) string {
	switch k {
	case Text:
		return `"x"`
	case Integer:
		return `1`
	case Flag:
		return `true`
	case Object:
		return `{}`
	case Objects:
		return `[{}]`
	case Texts:
		return `["x"]`
	case Scalars:
		return `["x"]`
	case Moment:
		return `"2026-11-13T09:30:00Z"`
	case Versions:
		return `[1]`
	case JSONs:
		return `[{"name": "X"}]`
	}
	return `{"name": "X"}`
}
