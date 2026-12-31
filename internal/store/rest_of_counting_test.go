package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/model"
)

// A rule says for which app its action works, and what the action uses is
// counted for that app (ADR-0147, items 1 and 2).
func TestAUseIsCountedForTheAppARuleNames(t *testing.T) {
	ctx := context.Background()
	l := newLimited(t, pointsOf())
	for _, app := range []string{`{"name": "Desk"}`, `{"name": "Books"}`} {
		if _, err := l.DefineApp(ctx, []byte(app), asSetup); err != nil {
			t.Fatal(err)
		}
	}
	const talk = `{"name": "Talk", "app": "Desk", "variables": {"question": {"type": "text"}, "about": {"type": "text"}, "answer": {"type": "text"}},
 "states": {"initial": "open", "list": ["open", "asked"]}, "transitions": [{"name": "ask", "from": "open", "to": "asked"}],
 "rules": [{"on": "enter", "state": "asked", "do": [{"action": "model.ask", "args": {"question": "question"}, "app": "%s", "into": {"answer": "answer"}}]}]}`
	if _, err := l.defineOpen(ctx, []byte(fmt.Sprintf(talk, "about")), asSetup); err != nil {
		t.Fatal(err)
	}
	for i, about := range []any{"books", nil, "Nowhere", "Books"} {
		id := fmt.Sprintf("t-%d", i)
		if _, err := l.Create(ctx, "Talk", Values{"question": "is it?", "about": about}, annUser, WithID(id)); err != nil {
			t.Fatal(err)
		}
		tried, err := l.Preview(ctx, "Talk", id, nil, "ask", annUser)
		if err != nil {
			t.Fatal(err)
		}
		app, _ := about.(string)
		if did := tried.Rules[0].Actions[0]; did.App != app || len(did.Args) != 1 {
			t.Errorf("%v: the preview says %s", about, mustJSON(did))
		}
		if _, err := l.Transition(ctx, "Talk", id, "ask", nil, annUser); err != nil {
			t.Fatal(err)
		}
		// Said at the commit that asks: what the document says afterwards
		// changes nothing.
		if _, err := l.Set(ctx, "Talk", id, Values{"about": "Desk"}, annUser); err != nil {
			t.Fatal(err)
		}
		rows, err := l.Outbox(ctx, OutboxFilter{DocID: id}, asSetup)
		if err != nil || len(rows) != 1 || rows[0].App != app || string(rows[0].Args) != `{"question":"is it?"}` {
			t.Errorf("%v: the outbox says %s %v", about, mustJSON(rows), err)
		}
		if n := l.drain(modelReply("small", 1000, 0, "end")); n != 1 {
			t.Fatalf("%v: %d requests", about, n)
		}
	}
	// A class that says nothing counts for its own app, or none.
	l.asks()
	l.drain(modelReply("small", 1000, 0, "end"))
	rows, err := l.Usage(ctx, UsageAsk{By: []string{"app"}}, olga)
	const want = `[{"by":{"app":""},"calls":1,"counts":{"points":7,"read":1000,"written":0}},{"by":{"app":"Books"},"calls":2,"counts":{"points":14,"read":2000,"written":0}},{"by":{"app":"Desk"},"calls":2,"counts":{"points":14,"read":2000,"written":0}}]`
	if got := string(mustJSON(rows)); err != nil || got != want {
		t.Errorf("by app: %s %v\nwant %s", got, err, want)
	}

	// What app may say, and beside which actions.
	for name, c := range map[string]struct{ def, want string }{
		"a number":            {fmt.Sprintf(talk, "1 + 1"), "/rules/0/do/0/app type_mismatch"},
		"an unknown variable": {fmt.Sprintf(talk, "abuot"), "/rules/0/do/0/app bad_formula"},
		"an engine's action": {strings.Replace(fmt.Sprintf(talk, "about"), `{"action": "model.ask", "args": {"question": "question"}, "app": "about", "into": {"answer": "answer"}}`,
			`{"action": "create", "class": "Note", "values": {"question": "question"}, "app": "about"}`, 1), "/rules/0/do/0 bad_json"},
		"an action without a connection": {strings.Replace(fmt.Sprintf(talk, "about"), `{"action": "model.ask", "args": {"question": "question"}, "app": "about", "into": {"answer": "answer"}}`,
			`{"action": "http.call", "args": {"url": "\"https://a.example\""}, "app": "about"}`, 1), "/rules/0/do/0/app not_allowed"},
	} {
		_, err := l.defineOpen(ctx, []byte(strings.Replace(c.def, `"Talk"`, `"Other"`, 1)), asSetup)
		var diags model.Diagnostics
		if !errors.As(err, &diags) || !strings.HasPrefix(diags[0].Path+" "+diags[0].Code, c.want) {
			t.Errorf("%s: want %s, got %v", name, c.want, err)
		}
	}
}

// The operator says the most a month may use, which nobody sets a limit
// above, and how much of a month is included, which stops nothing
// (ADR-0147, items 3 to 5).
func TestTheMostAndWhatIsIncluded(t *testing.T) {
	ctx := context.Background()
	usage := pointsOf()
	usage.Most, usage.Included = amount(20), amount(5)
	l := newLimited(t, usage)
	told := func() string {
		t.Helper()
		list, err := l.Connections(ctx, olga)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range list {
			if c.Name == "model" {
				if s := c.Limits["server"]; s != nil && s.Set != nil {
					s.Set.At = 0
				}
				return string(mustJSON([]any{c.Limits["server"], c.Most, c.Included}))
			}
		}
		return "nothing"
	}
	if got, want := told(), `[{"amount":20,"of":["points"],"used":0,"reached":false},20,5]`; got != want {
		t.Errorf("before anybody set a limit: %s, want %s", got, want)
	}
	if _, err := l.SetConnection(ctx, "model", ConnectionChange{Limits: map[string]*float64{"server": amount(20.5)}}, olga); refusedAs(err) != "out_of_range /limits/server" {
		t.Errorf("a limit above the most: %v", err)
	}
	// The organisation's own secrets have no most: it pays for them.
	l.set(ConnectionChange{Limits: map[string]*float64{"server": amount(20), "own": amount(1e9)}})
	l.set(ConnectionChange{Limits: map[string]*float64{"server": amount(10)}})
	if got, want := told(), `[{"amount":10,"of":["points"],"used":0,"reached":false,"set":{"by":"olga","kind":"person"}},20,5]`; got != want {
		t.Errorf("a limit under the most: %s, want %s", got, want)
	}
	// What is included is passed, and nothing stops; at the limit it does.
	l.asks()
	if n := l.drain(modelReply("small", 1000, 0, "end")); n != 1 {
		t.Errorf("under the limit %d requests went", n)
	}
	l.asks()
	if n := l.drain(modelReply("small", 1000, 0, "end")); n != 1 {
		t.Errorf("above what is included %d requests went", n)
	}
	waits := l.asks()
	if n := l.drain(); n != 0 || !strings.Contains(l.waits(waits), CodeLimitReached) {
		t.Errorf("at the limit %d requests went, and it waits: %s", n, l.waits(waits))
	}
	// Taken away, the most holds: 14 of 20 are used.
	l.set(ConnectionChange{Limits: map[string]*float64{"server": nil}})
	if n := l.drain(modelReply("small", 1000, 0, "end")); n != 1 {
		t.Errorf("under the most %d requests went", n)
	}
	l.asks()
	if n := l.drain(); n != 0 {
		t.Errorf("at the most %d requests went", n)
	}
	if got, want := told(), `[{"amount":20,"of":["points"],"used":21,"reached":true},20,5]`; got != want {
		t.Errorf("at the most: %s, want %s", got, want)
	}
	// An operator who lowers it stops what an administrator let through,
	// also after a restart.
	l.set(ConnectionChange{Limits: map[string]*float64{"server": amount(20)}})
	lower := pointsOf()
	lower.Most = amount(9)
	l.reopen(func(o *Options) { o.Usage = map[string]UsageOf{"model": lower} })
	if got, want := told(), `[{"amount":9,"of":["points"],"used":21,"reached":true},9,null]`; got != want {
		t.Errorf("after the operator lowered it: %s, want %s", got, want)
	}

	over, below := pointsOf(), pointsOf()
	over.Limit, over.Most = amount(10), amount(9)
	below.Included = amount(-1)
	for name, u := range map[string]map[string]UsageOf{
		"above its most": {"model": over}, "included of model": {"model": below}, "says more": {"model": pointsOf(), "chat": {With: "model", Most: amount(1)}},
	} {
		if err := CheckUsage(u); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The host program is told once that a limit is near and once that it is
// reached, and the change is kept (ADR-0147, items 6 and 7).
func TestALimitIsToldOfOnce(t *testing.T) {
	ctx := context.Background()
	l := newLimited(t, pointsOf())
	var news []string
	hears := func(o *Options) {
		o.LimitNews = func(n LimitNews) {
			news = append(news, fmt.Sprintf("%s %s %.2f %v", strings.Join(n.Connections, "+"), n.Secrets, n.Used, n.Reached))
		}
	}
	said := func(what string, want ...string) {
		t.Helper()
		if got := strings.Join(news, ", "); got != strings.Join(want, ", ") {
			t.Errorf("%s: told %q, want %q", what, got, want)
		}
		news = nil
	}
	uses := func(read int) {
		t.Helper()
		l.asks()
		if n := l.drain(modelReply("small", read, 0, "end")); n != 1 {
			t.Fatalf("%d requests went", n)
		}
	}
	l.reopen(hears)
	uses(100_000)
	said("without a limit")
	l.set(ConnectionChange{Limits: map[string]*float64{"server": amount(1400)}})
	uses(1000) // 1300 were used with the large request, 7 more now
	said("93 of 100", "model server 0.93 false")
	uses(1000)
	said("near still")
	l.reopen(hears)
	uses(1000)
	said("near after a restart")
	uses(20_000)
	said("reached", "model server 1.04 true")
	// Raised, it is told of again; the next month begins anew.
	l.set(ConnectionChange{Limits: map[string]*float64{"server": amount(1500)}})
	uses(1000)
	said("a higher limit is near", "model server 0.98 false")
	l.now = time.Date(2027, 2, 3, 12, 0, 0, 0, time.UTC)
	uses(1000)
	said("in the next month")
	uses(100_000)
	uses(30_000)
	said("near and reached in the next month", "model server 0.87 false", "model server 1.01 true")

	log, err := l.Log(ctx, LogFilter{Logs: []string{LogConnectionChanges}}, olga)
	if err != nil {
		t.Fatal(err)
	}
	kept := map[string]int{}
	for _, e := range log.Entries {
		if e.By == "" {
			kept[e.What+" "+e.On]++
		}
	}
	if got := fmt.Sprint(kept); got != "map[limit_near connection/model:3 limit_reached connection/model:2]" {
		t.Errorf("the log says %s", got)
	}
}

// An administrator takes the organisation's own secret away, once nothing
// goes with it (ADR-0147, items 8 to 10).
func TestAnOwnSecretIsTakenAway(t *testing.T) {
	ctx := context.Background()
	l := newLimited(t, pointsOf())
	gone := func(connection, name string, by Option) string {
		return refusedAs(l.RemoveSecret(ctx, connection, name, by))
	}
	if got := gone("model", "key", olga); got != "not_supported " {
		t.Errorf("a program that gives no way: %s", got)
	}
	l.reopen(func(o *Options) {
		o.RemoveOwnSecret = func(_ context.Context, connection, name string) error {
			l.own.drop(strings.ToLower(connection + "/" + name))
			return nil
		}
	})
	l.set(ConnectionChange{Secrets: SecretsOwn})
	for name, c := range map[string]struct {
		connection, secret string
		by                 Option
		want               string
	}{
		"a designer":               {"model", "key", danUser, "forbidden /system/administrators"},
		"an unknown connection":    {"teams", "key", olga, "unknown_connection /connection"},
		"one that is not lent":     {"slack", "token", olga, "not_allowed /connection"},
		"one the requests go with": {"model", "key", olga, "conflict /connection"},
	} {
		if got := gone(c.connection, c.secret, c.by); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
	l.set(ConnectionChange{Secrets: SecretsServer})
	if got := gone("MODEL", "key", olga); got != "<nil>" || l.own.String() != "map[]" || l.server.String() != "map[model/key:k slack/token:t]" {
		t.Errorf("taken away: %s, own %s, the server's %s", got, l.own, l.server)
	}
	if got := gone("model", "key", olga); got != "secret_unavailable /secret" {
		t.Errorf("taken away twice: %s", got)
	}
	if _, err := l.SetConnection(ctx, "model", ConnectionChange{Secrets: SecretsOwn}, olga); refusedAs(err) != "secret_unavailable /secrets" {
		t.Errorf("chosen once it is gone: %v", err)
	}
	log, err := l.Log(ctx, LogFilter{Logs: []string{LogConnectionChanges}, Limit: 1}, olga)
	if err != nil || len(log.Entries) != 1 || log.Entries[0].What != "remove_secret" || log.Entries[0].On != "secret/model/key" || log.Entries[0].By != "olga" {
		t.Errorf("the log says %s %v", mustJSON(log), err)
	}
}
