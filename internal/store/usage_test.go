package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

const (
	askModel = `{"name": "model.ask", "params": {"question": {"type": "text", "required": true}}, "returns": {"answer": "text"},
 "connection": {"name": "model", "secrets": ["key"]},
 "request": {"method": "POST", "url": "\"https://model.example/ask\"", "headers": {"X-Key": "SECRET(\"key\")"}, "body": {"q": "question"}},
 "ok": "JSONVALUE(BODY, \"stop\") = \"end\"",
 "result": {"answer": "JSONVALUE(BODY, \"text\")"}}`
	// A note that asks the model when it is sent.
	askingNote = `{"name": "%s", %s"variables": {"question": {"type": "text"}, "answer": {"type": "text"}},
 "states": {"initial": "open", "list": ["open", "asked"]}, "transitions": [{"name": "ask", "from": "open", "to": "asked"}],
 "rules": [{"on": "enter", "state": "asked", "do": [{"action": "model.ask", "args": {"question": "question"}, "into": {"answer": "answer"}}]}]}`
)

func modelReply(model string, in, out int, stop string) *fakeReply {
	return &fakeReply{Body: json.RawMessage(fmt.Sprintf(`{"model": %q, "text": "yes", "stop": %q, "usage": {"input_tokens": %d, "output_tokens": %d, "note": "x"}}`, model, stop, in, out))}
}

// Every reply on a counted connection is kept with who asked, whichever
// action and class the request came from, and usage adds the replies up
// (ADR-0134, items 6 to 8).
func TestWhatTheRequestsUsed(t *testing.T) {
	ctx := context.Background()
	net := &fakeOutbound{connections: map[string][]string{"model": {"model.example"}, "slack": {"slack.com"}}}
	server, own := newVault(map[string]string{"model/key": "k", "slack/token": "t"}), newVault(nil)
	// Half an hour past midnight in Warsaw, which is the day before in UTC.
	now := time.Date(2026, 11, 30, 23, 30, 0, 0, time.UTC)
	s := bankDatabase(t, Options{Outbound: net, HostAnswersFor: true, TimeZone: "Europe/Warsaw", Now: func() time.Time { return now },
		Secrets: server.get, Lent: []string{"model"}, OwnSecret: own.get, SetOwnSecret: own.put, Outbox: OutboxOptions{MaxAttempts: 5},
		Usage: map[string]UsageOf{"Model": {What: "model", Counts: map[string]string{"tokens_in": "usage.input_tokens", "tokens_out": "usage.output_tokens", "searches": "usage.searches"}}}})
	if _, err := s.DefineApp(ctx, []byte(`{"name": "Desk"}`), asSetup); err != nil {
		t.Fatal(err)
	}
	for _, def := range []string{askModel, slackPost} {
		if _, err := s.DefineAction(ctx, []byte(def), asSetup); err != nil {
			t.Fatal(err)
		}
	}
	for _, def := range []string{fmt.Sprintf(askingNote, "Note", `"app": "Desk", `), fmt.Sprintf(askingNote, "Memo", "")} {
		if _, err := s.defineOpen(ctx, []byte(def), asSetup); err != nil {
			t.Fatal(err)
		}
	}
	ann := As(Principal{ID: "ann", Kind: ActorPerson})
	forAnn := As(Principal{ID: "desk-agent", Kind: ActorAgent, For: "ann"})
	bob := As(Principal{ID: "bob", Kind: ActorPerson})
	asks := func(class, id string, by Option, replies ...*fakeReply) {
		t.Helper()
		net.script(replies...)
		if _, err := s.Create(ctx, class, Values{"question": "is it?"}, by, WithID(id)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Transition(ctx, class, id, "ask", nil, by); err != nil {
			t.Fatal(err)
		}
		for range replies {
			if _, err := s.Drain(ctx, asSetup); err != nil {
				t.Fatal(err)
			}
			now = now.Add(2 * time.Hour)
		}
		net.take()
	}
	usage := func(ask UsageAsk) string {
		t.Helper()
		rows, err := s.Usage(ctx, ask, olga)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range rows {
			out = append(out, string(mustJSON(r)))
		}
		return strings.Join(out, "\n")
	}
	check := func(what string, ask UsageAsk, want ...string) {
		t.Helper()
		if got := usage(ask); got != strings.Join(want, "\n") {
			t.Errorf("%s:\n%s\nwant\n%s", what, got, strings.Join(want, "\n"))
		}
	}

	check("before anything was asked", UsageAsk{}, `{"calls":0,"counts":{}}`)
	check("before anything was asked, by person", UsageAsk{By: []string{"user"}})

	// On 1 December in Warsaw: Ann asks, and her agent asks for her.
	asks("Note", "n-1", ann, modelReply("large", 100, 10, "end"))
	asks("Note", "n-2", forAnn, modelReply("small", 1000, 50, "end"))
	// A refusal of the action's own is used all the same.
	asks("Memo", "m-1", bob, modelReply("large", 200, 20, "cut"))
	// No answer twice, then one: only the answer is counted.
	asks("Memo", "m-2", bob, &fakeReply{Status: 529, Body: json.RawMessage(`{"usage": {"input_tokens": 9999}}`)}, &fakeReply{NoReply: "the line dropped"}, modelReply("large", 300, 30, "end"))
	// A refusal of the service is not counted.
	asks("Memo", "m-3", bob, &fakeReply{Status: 400, Body: json.RawMessage(`{"usage": {"input_tokens": 9999}}`)})
	// A reply that is no JSON, and one whose numbers are none, are calls
	// without counts.
	asks("Memo", "m-4", bob, &fakeReply{Text: "event: message_start"})
	asks("Memo", "m-5", bob, &fakeReply{Body: json.RawMessage(`{"model": 7, "stop": "end", "usage": {"input_tokens": "12", "output_tokens": -4, "searches": null}}`)})
	// A step the clock takes asks for whoever's change set the clock.
	if _, err := s.defineOpen(ctx, []byte(strings.Replace(fmt.Sprintf(askingNote, "Reminder", `"app": "Desk", `), `{"name": "ask", "from": "open", "to": "asked"}`,
		`{"name": "due", "automatic": true, "from": "open", "to": "asked", "after": "1h"}`, 1)), asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "Reminder", Values{"question": "is it?"}, bob, WithID("r-1")); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Hour)
	net.script(modelReply("small", 3, 1, "end"))
	for range 2 {
		if _, err := s.Drain(ctx, asSetup); err != nil {
			t.Fatal(err)
		}
	}
	// A connection nobody counts leaves no row.
	net.script(&fakeReply{Body: json.RawMessage(`{"ok": "TRUE"}`)})
	if _, err := s.TryAction(ctx, "slack.post", Values{"channel": "a", "text": "b"}, asSetup); err != nil {
		t.Fatal(err)
	}
	// A trial is counted, for whoever tries: in no document.
	net.script(modelReply("small", 7, 1, "end"))
	now = time.Date(2026, 12, 2, 22, 59, 0, 0, time.UTC)
	if out, err := s.TryAction(ctx, "model.ask", Values{"question": "?"}, olgaBoth); err != nil || !out.OK {
		t.Fatalf("%+v %v", out, err)
	}
	// With the organisation's own secret, a minute later: the next day.
	if err := s.SetSecret(ctx, "model", "key", "own", olga); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetConnection(ctx, "model", ConnectionChange{Secrets: "own"}, olga); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	asks("Note", "n-3", ann, &fakeReply{Body: json.RawMessage(`{"model": "large", "stop": "end", "usage": {"input_tokens": 5, "output_tokens": 0, "searches": 2}}`)})

	check("everything", UsageAsk{}, `{"calls":9,"counts":{"searches":2,"tokens_in":1615,"tokens_out":112}}`)
	check("by what was used", UsageAsk{By: []string{"what"}},
		`{"by":{"what":""},"calls":2,"counts":{}}`,
		`{"by":{"what":"large"},"calls":4,"counts":{"searches":2,"tokens_in":605,"tokens_out":60}}`,
		`{"by":{"what":"small"},"calls":3,"counts":{"tokens_in":1010,"tokens_out":52}}`)
	check("by person, the agent's with hers", UsageAsk{By: []string{"user"}},
		`{"by":{"user":"ann"},"calls":3,"counts":{"searches":2,"tokens_in":1105,"tokens_out":60}}`,
		`{"by":{"user":"bob"},"calls":5,"counts":{"tokens_in":503,"tokens_out":51}}`,
		`{"by":{"user":"olga"},"calls":1,"counts":{"tokens_in":7,"tokens_out":1}}`)
	check("by app and class", UsageAsk{By: []string{"app", "class"}},
		`{"by":{"app":"","class":""},"calls":1,"counts":{"tokens_in":7,"tokens_out":1}}`,
		`{"by":{"app":"","class":"Memo"},"calls":4,"counts":{"tokens_in":500,"tokens_out":50}}`,
		`{"by":{"app":"Desk","class":"Note"},"calls":3,"counts":{"searches":2,"tokens_in":1105,"tokens_out":60}}`,
		`{"by":{"app":"Desk","class":"Reminder"},"calls":1,"counts":{"tokens_in":3,"tokens_out":1}}`)
	check("by whose secrets", UsageAsk{By: []string{"secrets", "connection", "action"}},
		`{"by":{"action":"model.ask","connection":"Model","secrets":"own"},"calls":1,"counts":{"searches":2,"tokens_in":5,"tokens_out":0}}`,
		`{"by":{"action":"model.ask","connection":"Model","secrets":"server"},"calls":8,"counts":{"tokens_in":1610,"tokens_out":112}}`)
	// The days are those of the database's time zone.
	check("by day, for one person", UsageAsk{By: []string{"day", "secrets"}, Since: "2026-12-02"},
		`{"by":{"day":"2026-12-02","secrets":"server"},"calls":1,"counts":{"tokens_in":7,"tokens_out":1}}`,
		`{"by":{"day":"2026-12-03","secrets":"own"},"calls":1,"counts":{"searches":2,"tokens_in":5,"tokens_out":0}}`)
	check("until a day it does not hold", UsageAsk{Since: "2026-12-01", Until: "2026-12-02"}, `{"calls":7,"counts":{"tokens_in":1603,"tokens_out":111}}`)
	check("November, in Warsaw", UsageAsk{Until: "2026-12-01"}, `{"calls":0,"counts":{}}`)
	check("by document", UsageAsk{By: []string{"document"}, Since: "2026-12-03"}, `{"by":{"document":"Note/n-3"},"calls":1,"counts":{"searches":2,"tokens_in":5,"tokens_out":0}}`)

	// Whose it is and how it is asked.
	for name, c := range map[string]struct {
		by   Option
		ask  UsageAsk
		want string
	}{
		"a designer":              {danUser, UsageAsk{}, "forbidden /system/administrators"},
		"a member of finance":     {annUser, UsageAsk{}, "forbidden /system/administrators"},
		"a day that is none":      {olga, UsageAsk{Since: "December"}, "bad_value /since"},
		"a moment":                {olga, UsageAsk{Until: "2026-12-01 10:00:00"}, "bad_value /until"},
		"a period of no day":      {olga, UsageAsk{Since: "2026-12-01", Until: "2026-12-01"}, "bad_value "},
		"added up by the moon":    {olga, UsageAsk{By: []string{"day", "moon"}}, "not_in_values /by/1"},
		"added up by a day twice": {olga, UsageAsk{By: []string{"day", "day"}}, "duplicate /by/1"},
	} {
		if _, err := s.Usage(ctx, c.ask, c.by); refusedAs(err) != c.want {
			t.Errorf("%s: want %s, got %v", name, c.want, err)
		}
	}
	list, err := s.Connections(ctx, olga)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(mustJSON(list)); !strings.Contains(got, `"name":"model","lent":true`) || !strings.Contains(got, `"counts":["searches","tokens_in","tokens_out"]`) || strings.Count(got, `"counts"`) != 1 {
		t.Errorf("the connections: %s", got)
	}
}

// A request that is sent again is counted again, and what a caller who
// left has used is counted all the same (ADR-0134, item 7).
func TestAUseIsCountedAtEveryReply(t *testing.T) {
	ctx := context.Background()
	net := &fakeOutbound{connections: map[string][]string{"model": {"model.example"}}}
	now := start
	s := bankDatabase(t, Options{Outbound: net, Secrets: newVault(map[string]string{"model/key": "k"}).get, Now: func() time.Time { return now },
		Usage: map[string]UsageOf{"model": {Counts: map[string]string{"tokens": "usage.input_tokens"}}}})
	if _, err := s.DefineAction(ctx, []byte(askModel), asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.defineOpen(ctx, []byte(fmt.Sprintf(askingNote, "Note", "")), asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "Note", Values{"question": "?"}, annUser, WithID("n-1")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Transition(ctx, "Note", "n-1", "ask", nil, annUser); err != nil {
		t.Fatal(err)
	}
	total := func() string {
		t.Helper()
		rows, err := s.Usage(ctx, UsageAsk{}, olga)
		if err != nil {
			t.Fatal(err)
		}
		return string(mustJSON(rows))
	}
	// The reply came, and the mark that it did failed: the row runs again.
	failed := false
	s.testStep = func(step string, _ *outboxRow) *Error {
		if step == "performed" && !failed {
			failed = true
			return &Error{Code: CodeStorage, Message: "the disk is full"}
		}
		return nil
	}
	net.script(modelReply("m", 10, 1, "end"), modelReply("m", 10, 1, "end"))
	for range 2 {
		if _, err := s.Drain(ctx, asSetup); err != nil {
			t.Fatal(err)
		}
		now = now.Add(time.Hour)
	}
	if doc, err := s.Get(ctx, "Note", "n-1", annUser); err != nil || doc.Values["answer"] != "yes" {
		t.Fatalf("the note: %+v %v", doc, err)
	}
	if got := total(); got != `[{"calls":2,"counts":{"tokens":20}}]` {
		t.Errorf("two replies to one action: %s", got)
	}
	// The caller leaves while the model answers.
	leaving, leave := context.WithCancel(ctx)
	s.outbound = leavesAtTheReply{net, leave}
	net.script(modelReply("m", 5, 1, "end"))
	_, _ = s.TryAction(leaving, "model.ask", Values{"question": "?"}, olgaBoth)
	if got := total(); got != `[{"calls":3,"counts":{"tokens":25}}]` {
		t.Errorf("after a caller who left: %s", got)
	}
	// What was used is a name of at most 200 characters.
	if got := cutTo(strings.Repeat("ż", 300), maxUsageName); got != strings.Repeat("ż", 200) || cutTo("abc", 3) != "abc" || cutTo("", 3) != "" {
		t.Errorf("a long name is cut to %d", len([]rune(got)))
	}
}

// leavesAtTheReply is a network during whose request the caller leaves.
type leavesAtTheReply struct {
	*fakeOutbound
	leave func()
}

func (l leavesAtTheReply) Send(ctx context.Context, req *OutboundRequest) (*OutboundReply, error) {
	reply, err := l.fakeOutbound.Send(ctx, req)
	l.leave()
	return reply, err
}

// A question whose answer has too many rows is refused, and never
// answered in part.
func TestAnAnswerOfTooManyRows(t *testing.T) {
	ctx := context.Background()
	s := bankDatabase(t, Options{})
	fill := func(from, to int) {
		t.Helper()
		if err := s.writeUsers(ctx, func(w execer, _ int64) error {
			_, err := w.ExecContext(ctx, `WITH RECURSIVE n(i) AS (SELECT CAST(? AS INTEGER) UNION ALL SELECT i + 1 FROM n WHERE i < ?)
INSERT INTO fado_usage (at, day, connection, secrets, what, action, app, class, document, by_id, by_kind, by_for)
SELECT 0, 20000, 'c', 'server', 'm', 'a.b', '', 'N', 'N/' || i, 'ann', 'person', '' FROM n`, from, to)
			return err
		}, func() {}); err != nil {
			t.Fatal(err)
		}
	}
	fill(1, maxUsageRows)
	if rows, err := s.Usage(ctx, UsageAsk{By: []string{"document"}}, olga); err != nil || len(rows) != maxUsageRows {
		t.Errorf("%d rows, %v", len(rows), err)
	}
	fill(maxUsageRows+1, maxUsageRows+1)
	if _, err := s.Usage(ctx, UsageAsk{By: []string{"document"}}, olga); refusedAs(err) != "out_of_range " {
		t.Errorf("one row more: %v", err)
	}
	if rows, err := s.Usage(ctx, UsageAsk{By: []string{"what"}}, olga); err != nil || len(rows) != 1 || rows[0].Calls != maxUsageRows+1 {
		t.Errorf("added up by less: %+v, %v", rows, err)
	}
}
