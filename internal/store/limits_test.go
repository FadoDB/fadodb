package store

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"time"
)

// pointsOf are invented rates: a reply of small costs 7 for a thousand
// read and 11 for a thousand written, more for a large request, and less
// from March on; any other name costs ten times as much.
func pointsOf() UsageOf {
	return UsageOf{What: "model", Counts: map[string]string{"read": "usage.input_tokens", "written": "usage.output_tokens"},
		Cost: &UsageCost{Name: "points", Per: 1000, Size: []string{"read"}, Rates: []UsageRate{
			{What: "small", Each: map[string]float64{"read": 7, "written": 11}},
			{What: "small", From: "2027-03-01", Each: map[string]float64{"read": 6, "written": 9}},
			{What: "small", Over: 50_000, Each: map[string]float64{"read": 13, "written": 17}},
			{What: AnyUse, Each: map[string]float64{"read": 70, "written": 110}},
		}}}
}

func amount(n float64) *float64 { return &n }

// limited is a database whose requests to a model cost something, on a
// clock the test moves.
type limited struct {
	*Store
	t      *testing.T
	net    *fakeOutbound
	server *vault
	own    *vault
	now    time.Time
	o      Options
	n      int
}

func newLimited(t *testing.T, usage UsageOf) *limited {
	t.Helper()
	l := &limited{t: t, now: time.Date(2027, 1, 20, 12, 0, 0, 0, time.UTC),
		net:    &fakeOutbound{connections: map[string][]string{"model": {"model.example"}, "slack": {"slack.com"}}},
		server: newVault(map[string]string{"model/key": "k", "slack/token": "t"}), own: newVault(map[string]string{"model/key": "own"})}
	l.o = Options{Outbound: l.net, HostAnswersFor: true, TimeZone: "Europe/Warsaw", Now: func() time.Time { return l.now },
		Secrets: l.server.get, Lent: []string{"model"}, OwnSecret: l.own.get, SetOwnSecret: l.own.put, Usage: map[string]UsageOf{"model": usage}}
	l.Store = bankDatabase(t, l.o)
	ctx := context.Background()
	for _, def := range []string{askModel, slackPost} {
		if _, err := l.DefineAction(ctx, []byte(def), asSetup); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := l.defineOpen(ctx, []byte(fmt.Sprintf(askingNote, "Note", "")), asSetup); err != nil {
		t.Fatal(err)
	}
	return l
}

// reopen closes the database and opens it again, as a restart does.
func (l *limited) reopen(change func(o *Options)) {
	l.t.Helper()
	path := l.path
	if err := l.Close(); err != nil {
		l.t.Fatal(err)
	}
	o := l.o
	o.Users = true
	o.Outbox.Manual = true
	if change != nil {
		change(&o)
	}
	s, err := Open(path, o)
	if err != nil {
		l.t.Fatal(err)
	}
	l.Store = s
	l.t.Cleanup(func() { s.Close() })
}

// asks queues a question in a note of its own, and answers its id.
func (l *limited) asks() string { return l.asksIn("Note") }

func (l *limited) asksIn(class string) string {
	l.t.Helper()
	l.n++
	id, ctx := fmt.Sprintf("n-%d", l.n), context.Background()
	if _, err := l.Create(ctx, class, Values{"question": "is it?"}, annUser, WithID(id)); err != nil {
		l.t.Fatal(err)
	}
	if _, err := l.Transition(ctx, class, id, "ask", nil, annUser); err != nil {
		l.t.Fatal(err)
	}
	return id
}

// drain runs what is due and answers how many requests were sent. A
// reply nobody asked for is forgotten.
func (l *limited) drain(replies ...*fakeReply) int {
	l.t.Helper()
	l.net.script(replies...)
	if _, err := l.Drain(context.Background(), asSetup); err != nil {
		l.t.Fatal(err)
	}
	sent := len(l.net.take())
	l.net.mu.Lock()
	l.net.replies = nil
	l.net.mu.Unlock()
	return sent
}

func (l *limited) set(change ConnectionChange) *ConnectionInfo {
	l.t.Helper()
	info, err := l.SetConnection(context.Background(), "model", change, olga)
	if err != nil {
		l.t.Fatal(err)
	}
	return info
}

// limits are the limits of the model as an administrator lists them,
// with how many actions wait.
func (l *limited) limits() string {
	l.t.Helper()
	list, err := l.Connections(context.Background(), olga)
	if err != nil {
		l.t.Fatal(err)
	}
	for _, c := range list {
		if c.Name == "model" {
			for _, limit := range c.Limits {
				if limit.Set != nil {
					limit.Set.At = 0
				}
			}
			return fmt.Sprintf("%s resting %d", mustJSON(c.Limits), c.Resting)
		}
	}
	return "no model"
}

// waits is the row of the last question: its status, its code and how
// often it was tried.
func (l *limited) waits(id string) string { return l.waitsIn("Note", id) }

func (l *limited) waitsIn(class, id string) string {
	l.t.Helper()
	rows, err := l.Outbox(context.Background(), OutboxFilter{Class: class, DocID: id}, asSetup)
	if err != nil || len(rows) != 1 {
		l.t.Fatalf("the row of %s: %+v %v", id, rows, err)
	}
	return strings.TrimSpace(fmt.Sprintf("%s %s tried %d", rows[0].Status, rows[0].ErrorCode, rows[0].Attempts))
}

// The cost is worked out once for each reply, with the rate of its name,
// its size and its day, and usage adds it up beside the counts (ADR-0138,
// items 1, 3 and 4).
func TestWhatAReplyCosts(t *testing.T) {
	l := newLimited(t, pointsOf())
	ctx := context.Background()
	points := func(reply *fakeReply) float64 {
		t.Helper()
		sum := func() float64 {
			rows, err := l.Usage(ctx, UsageAsk{}, olga)
			if err != nil {
				t.Fatal(err)
			}
			return rows[0].Counts["points"]
		}
		before := sum()
		l.asks()
		if l.drain(reply) != 1 {
			t.Fatal("the request was not sent")
		}
		return math.Round((sum()-before)*1e9) / 1e9
	}
	for _, c := range []struct {
		what  string
		now   time.Time
		reply *fakeReply
		want  float64
	}{
		{"the case of the record", l.now, modelReply("small", 2000, 500, "end"), 19.5},
		{"at the size, not over it", l.now, modelReply("small", 50_000, 0, "end"), 350},
		{"over the size, all of it", l.now, modelReply("small", 50_001, 1000, "end"), 667.013},
		{"a name with no rate", l.now, modelReply("huge", 1000, 100, "end"), 81},
		{"a name in other letters", l.now, modelReply("Small", 1000, 0, "end"), 70},
		{"no name", l.now, &fakeReply{Body: json.RawMessage(`{"stop": "end", "usage": {"input_tokens": 10}}`)}, 0.7},
		{"a reply the action refuses", l.now, modelReply("small", 1000, 0, "cut"), 7},
		{"no numbers", l.now, &fakeReply{Body: json.RawMessage(`{"model": "small", "stop": "end"}`)}, 0},
		// The new rates replace the step for a large request too.
		{"the last minute of February in Warsaw", time.Date(2027, 2, 28, 22, 59, 0, 0, time.UTC), modelReply("small", 60_000, 0, "end"), 780},
		{"the first of March in Warsaw", time.Date(2027, 2, 28, 23, 0, 0, 0, time.UTC), modelReply("small", 60_000, 1000, "end"), 369},
		{"the other names keep theirs", time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC), modelReply("huge", 1000, 0, "end"), 70},
	} {
		l.now = c.now
		if got := points(c.reply); got != c.want {
			t.Errorf("%s: %v points, want %v", c.what, got, c.want)
		}
	}
	// What went with the organisation's own secret has no cost: the rates
	// are the operator's.
	l.set(ConnectionChange{Secrets: SecretsOwn})
	if got := points(modelReply("small", 1000, 1000, "end")); got != 0 {
		t.Errorf("with the own secret: %v points", got)
	}
	rows, err := l.Usage(ctx, UsageAsk{By: []string{"secrets"}, Since: "2027-04-01"}, olga)
	if got := string(mustJSON(rows)); err != nil || got != `[{"by":{"secrets":"own"},"calls":1,"counts":{"read":1000,"written":1000}},{"by":{"secrets":"server"},"calls":1,"counts":{"points":70,"read":1000,"written":0}}]` {
		t.Errorf("by whose secrets: %s %v", got, err)
	}
	// Other rates after a restart change nothing that was kept.
	before, _ := l.Usage(ctx, UsageAsk{}, olga)
	l.reopen(func(o *Options) {
		u := pointsOf()
		u.Cost.Rates = []UsageRate{{What: AnyUse, Each: map[string]float64{"read": 1000, "written": 1000}}}
		o.Usage = map[string]UsageOf{"model": u}
	})
	if after, err := l.Usage(ctx, UsageAsk{}, olga); err != nil || string(mustJSON(after)) != string(mustJSON(before)) {
		t.Errorf("after other rates: %s, before %s, %v", mustJSON(after), mustJSON(before), err)
	}
}

// Rates that leave something out are refused before the database is
// opened, and what is said of them holds no figure (ADR-0138, items 2 and
// 5).
func TestRatesThatLeaveSomethingOut(t *testing.T) {
	const secretFigure = 987654
	each := func() map[string]float64 { return map[string]float64{"read": secretFigure, "written": secretFigure} }
	for name, c := range map[string]struct {
		change func(u *UsageOf)
		want   string
	}{
		"no name":               {func(u *UsageOf) { u.Cost.Name = "" }, "its name is"},
		"the name of a count":   {func(u *UsageOf) { u.Cost.Name = "Read" }, "as one of the counts is"},
		"for less than none":    {func(u *UsageOf) { u.Cost.Per = -secretFigure }, "per is how many"},
		"for no number":         {func(u *UsageOf) { u.Cost.Per = math.NaN() }, "per is how many"},
		"a size of nothing":     {func(u *UsageOf) { u.Cost.Size = []string{"weight"} }, `size has "weight"`},
		"a size twice":          {func(u *UsageOf) { u.Cost.Size = []string{"read", "read"} }, "is there twice"},
		"no rates":              {func(u *UsageOf) { u.Cost.Rates = nil }, `no rate is for "*"`},
		"no rate for any other": {func(u *UsageOf) { u.Cost.Rates = u.Cost.Rates[:3] }, `no rate is for "*"`},
		"a rate of nothing":     {func(u *UsageOf) { u.Cost.Rates[0].What = "" }, "rate 1 has no what"},
		"a count left out":      {func(u *UsageOf) { u.Cost.Rates[1].Each = map[string]float64{"read": secretFigure} }, `rate 2, of "small" from 2027-03-01 leaves out written`},
		"a count too many": {func(u *UsageOf) {
			u.Cost.Rates[3].Each = map[string]float64{"read": 1, "written": 1, "searches": secretFigure}
		}, `rate 4, of "*" has "searches"`},
		"a rate below 0":          {func(u *UsageOf) { u.Cost.Rates[0].Each["read"] = -secretFigure }, "the rate of read is not a number of 0 or more"},
		"a rate that is no rate":  {func(u *UsageOf) { u.Cost.Rates[0].Each["read"] = math.Inf(1) }, "the rate of read is not a number of 0 or more"},
		"a day that is none":      {func(u *UsageOf) { u.Cost.Rates[1].From = "March" }, "from is the first day"},
		"a size below 0":          {func(u *UsageOf) { u.Cost.Rates[2].Over = -secretFigure }, "over is a size"},
		"over no size":            {func(u *UsageOf) { u.Cost.Size = nil }, "size does not say"},
		"the same twice":          {func(u *UsageOf) { u.Cost.Rates = append(u.Cost.Rates, UsageRate{What: "small", Each: each()}) }, "is there twice"},
		"only from a day on":      {func(u *UsageOf) { u.Cost.Rates[3].From = "2027-01-01" }, `the rates of "*" all have a from`},
		"only for large requests": {func(u *UsageOf) { u.Cost.Rates[1].Over = secretFigure }, `the rates of "small" from 2027-03-01 all have an over`},
		"a limit below 0":         {func(u *UsageOf) { u.Limit = amount(-secretFigure) }, "the limit of model"},
		"a limit of no number":    {func(u *UsageOf) { u.Limit = amount(math.NaN()) }, "the limit of model"},
		"a total of nothing":      {func(u *UsageOf) { u.Total = []string{"read", "weight"} }, "the total of model"},
		"a total twice":           {func(u *UsageOf) { u.Total = []string{"read", "read"} }, "the total of model"},
		"a total of the cost":     {func(u *UsageOf) { u.Total = []string{"points"} }, "the total of model"},
	} {
		u := pointsOf()
		c.change(&u)
		err := CheckUsage(map[string]UsageOf{"model": u})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want %q, got %v", name, c.want, err)
			continue
		}
		if strings.Contains(err.Error(), "987654") {
			t.Errorf("%s: the figure is told: %v", name, err)
		}
	}
	if err := CheckUsage(map[string]UsageOf{"model": pointsOf()}); err != nil {
		t.Errorf("the rates of the record: %v", err)
	}
}

// At the limit nothing is sent and the work waits, with no attempt used;
// it goes on by itself once a person raises the limit, takes it away or
// chooses the other secrets, and when the next month begins (ADR-0138,
// items 6 to 10 and 12).
func TestALimitAndTheWorkThatWaits(t *testing.T) {
	l := newLimited(t, pointsOf())
	ctx := context.Background()
	if got := l.limits(); got != "null resting 0" {
		t.Errorf("before a limit: %s", got)
	}
	info := l.set(ConnectionChange{Limits: map[string]*float64{"server": amount(20)}})
	if info.Cost != "points" || info.Limits["server"] == nil || info.Limits["server"].Set.By != "olga" || info.Limits["server"].Set.At != l.now.Unix() {
		t.Errorf("the answer: %s", mustJSON(info))
	}
	// 19.5 points are below the limit, so one more goes, and passes it.
	first := l.asks()
	if n := l.drain(modelReply("small", 2000, 500, "end")); n != 1 || l.waits(first) != "done  tried 1" {
		t.Fatalf("%d requests below the limit, %s", n, l.waits(first))
	}
	l.asks()
	if n := l.drain(modelReply("small", 1000, 0, "end")); n != 1 {
		t.Fatalf("%d requests that pass the limit", n)
	}
	third, fourth := l.asks(), l.asks()
	if n := l.drain(modelReply("small", 1, 1, "end")); n != 0 {
		t.Fatalf("%d requests at the limit", n)
	}
	if got := l.waits(third) + ", " + l.waits(fourth); got != "pending limit_reached tried 0, pending limit_reached tried 0" {
		t.Errorf("at the limit: %s", got)
	}
	if got := l.limits(); got != `{"server":{"amount":20,"of":["points"],"used":26.5,"reached":true,"set":{"by":"olga","kind":"person"}}} resting 2` {
		t.Errorf("the limits: %s", got)
	}
	// They wait until February begins in Warsaw, and nothing is due before.
	rows, _ := l.Outbox(ctx, OutboxFilter{Class: "Note", DocID: third}, asSetup)
	if want := time.Date(2027, 1, 31, 23, 0, 0, 0, time.UTC).Unix(); rows[0].DueAt != want {
		t.Errorf("due at %s, want %s", time.Unix(rows[0].DueAt, 0).UTC(), time.Unix(want, 0).UTC())
	}
	if strings.ContainsAny(rows[0].ErrorMessage, "0123456789") {
		t.Errorf("the message tells a figure: %s", rows[0].ErrorMessage)
	}
	// A trial is refused, an action on another connection goes, and people
	// work as before.
	if out, err := l.TryAction(ctx, "model.ask", Values{"question": "?"}, olgaBoth); err != nil || out.OK || out.Code != CodeLimitReached {
		t.Errorf("a trial at the limit: %+v %v", out, err)
	}
	l.net.script(&fakeReply{URL: "https://slack.com/api/chat.postMessage", Body: json.RawMessage(`{"ok": "TRUE"}`)}, &fakeReply{Body: json.RawMessage(`{"ok": "TRUE"}`)})
	if out, err := l.TryAction(ctx, "slack.post", Values{"channel": "a", "text": "b"}, asSetup); err != nil || out.Code == CodeLimitReached {
		t.Errorf("another connection: %+v %v", out, err)
	}
	l.net.take()

	// Still too little: they look again, and wait on.
	l.set(ConnectionChange{Limits: map[string]*float64{"server": amount(26.5)}})
	if n := l.drain(modelReply("small", 1, 1, "end")); n != 0 || l.waits(third) != "pending limit_reached tried 0" {
		t.Errorf("a limit that is used up already: %d sent, %s", n, l.waits(third))
	}
	// Raised, they go by themselves: the first of them passes the limit.
	l.set(ConnectionChange{Limits: map[string]*float64{"server": amount(27)}})
	if n := l.drain(modelReply("small", 1000, 0, "end"), modelReply("small", 1000, 0, "end")); n != 1 || l.waits(third) != "done  tried 1" || l.waits(fourth) != "pending limit_reached tried 0" {
		t.Errorf("raised: %d sent, %s, %s", n, l.waits(third), l.waits(fourth))
	}
	if doc, err := l.Get(ctx, "Note", third, annUser); err != nil || doc.Values["answer"] != "yes" {
		t.Errorf("the note that waited: %+v %v", doc, err)
	}
	// With the own secret, whose month has no limit, the other goes.
	l.set(ConnectionChange{Secrets: SecretsOwn})
	if n := l.drain(modelReply("small", 400, 100, "end")); n != 1 || l.waits(fourth) != "done  tried 1" {
		t.Errorf("with the own secret: %d sent, %s", n, l.waits(fourth))
	}
	// Its limit is in the counts added up, and holds beside the other.
	l.set(ConnectionChange{Limits: map[string]*float64{"own": amount(500)}})
	fifth := l.asks()
	if n := l.drain(modelReply("small", 1, 1, "end")); n != 0 {
		t.Errorf("at the limit of the own: %d sent", n)
	}
	if got := l.limits(); got != `{"own":{"amount":500,"of":["read","written"],"used":500,"reached":true,"set":{"by":"olga","kind":"person"}},"server":{"amount":27,"of":["points"],"used":33.5,"reached":true,"set":{"by":"olga","kind":"person"}}} resting 1` {
		t.Errorf("both limits: %s", got)
	}
	// Taken away, it goes.
	l.set(ConnectionChange{Limits: map[string]*float64{"own": nil}})
	if n := l.drain(modelReply("small", 1, 1, "end")); n != 1 || l.waits(fifth) != "done  tried 1" {
		t.Errorf("without the limit: %d sent, %s", n, l.waits(fifth))
	}
	// Back on the server's, at its limit: the next month lets it go.
	l.set(ConnectionChange{Secrets: SecretsServer})
	sixth := l.asks()
	l.drain()
	l.now = time.Date(2027, 1, 31, 22, 59, 59, 0, time.UTC)
	if n := l.drain(modelReply("small", 1, 1, "end")); n != 0 || l.waits(sixth) != "pending limit_reached tried 0" {
		t.Errorf("the last second of January: %d sent, %s", n, l.waits(sixth))
	}
	l.now = l.now.Add(time.Second)
	if n := l.drain(modelReply("small", 1000, 0, "end")); n != 1 || l.waits(sixth) != "done  tried 1" {
		t.Errorf("the first second of February: %d sent, %s", n, l.waits(sixth))
	}
	if got := l.limits(); !strings.Contains(got, `"used":7,"reached":false`) {
		t.Errorf("February began: %s", got)
	}
}

// A limit is an administrator's to set, in person, on a connection that
// is counted (ADR-0138, items 6 and 7).
func TestWhoSetsALimit(t *testing.T) {
	l := newLimited(t, pointsOf())
	ctx := context.Background()
	limits := func(name string, n *float64) ConnectionChange {
		return ConnectionChange{Limits: map[string]*float64{name: n}}
	}
	agent := As(Principal{ID: "olga-agent", Kind: ActorAgent, For: "olga", System: []string{GroupAdministrators}})
	service := As(Principal{ID: "nightly", Kind: ActorService, System: []string{GroupAdministrators}})
	for name, c := range map[string]struct {
		by         Option
		connection string
		change     ConnectionChange
		want       string
	}{
		"a designer":                 {danUser, "model", limits("server", amount(1)), "forbidden /system/administrators"},
		"her agent":                  {agent, "model", limits("server", amount(1)), "forbidden /limits"},
		"her agent, taking it away":  {agent, "model", limits("server", nil), "forbidden /limits"},
		"her agent, beside a choice": {agent, "model", ConnectionChange{Secrets: "own", Limits: limits("own", amount(1)).Limits}, "forbidden /limits"},
		"a service":                  {service, "model", limits("server", amount(1)), "forbidden /limits"},
		"nothing at all":             {olga, "model", ConnectionChange{}, "required /secrets"},
		"for other secrets":          {olga, "model", limits("hers", amount(1)), "not_in_values /limits/hers"},
		"below 0":                    {olga, "model", limits("server", amount(-1)), "out_of_range /limits/server"},
		"no number":                  {olga, "model", limits("server", amount(math.NaN())), "out_of_range /limits/server"},
		"a connection not counted":   {olga, "slack", limits("server", amount(1)), "not_allowed /limits/server"},
		"no such connection":         {olga, "moon", limits("server", amount(1)), "unknown_connection /connection"},
	} {
		if _, err := l.SetConnection(ctx, c.connection, c.change, c.by); refusedAs(err) != c.want {
			t.Errorf("%s: want %s, got %v", name, c.want, err)
		}
	}
	if got := l.limits(); got != "null resting 0" {
		t.Errorf("after the refusals: %s", got)
	}
	// An agent may still choose the secrets, as before.
	if _, err := l.SetConnection(ctx, "model", ConnectionChange{Secrets: "own"}, agent); err != nil {
		t.Errorf("an agent of an administrator chooses the secrets: %v", err)
	}
	// Both in one command, and the same again changes nothing.
	changes := func() int {
		var n int
		if err := l.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM fado_connection_changes WHERE what <> ?", ConnectionSecretSet).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	both := ConnectionChange{Secrets: "server", Limits: map[string]*float64{"server": amount(0), "own": amount(5)}}
	before := changes()
	l.set(both)
	if got := changes() - before; got != 3 {
		t.Errorf("%d changes kept, want the choice and two limits", got)
	}
	l.set(both)
	l.set(ConnectionChange{Limits: map[string]*float64{"server": amount(0)}})
	if got := changes() - before; got != 3 {
		t.Errorf("the same again: %d changes", got)
	}
	// A limit of 0 lets nothing go.
	l.asks()
	if n := l.drain(modelReply("small", 1, 1, "end")); n != 0 {
		t.Errorf("a limit of 0: %d sent", n)
	}
	// On a connection the server does not lend there is one set.
	l.reopen(func(o *Options) { o.Lent = nil })
	if _, err := l.SetConnection(ctx, "model", limits("own", amount(9)), olga); refusedAs(err) != "not_allowed /limits/own" {
		t.Errorf("a limit for secrets there are none of: %v", err)
	}
	if _, err := l.SetConnection(ctx, "model", ConnectionChange{Limits: map[string]*float64{"own": nil, "server": amount(3)}}, olga); err != nil {
		t.Errorf("one taken away and one set: %v", err)
	}
}

// The first limit is the operator's; a limit outlives a restart, with
// what the month used, and one set in numbers that are counted no more
// stops the requests until a person sets it again (ADR-0138, items 8 and
// 11).
func TestALimitAcrossARestart(t *testing.T) {
	usage := pointsOf()
	usage.Limit = amount(10)
	l := newLimited(t, usage)
	first := func(n float64) string {
		return fmt.Sprintf(`{"server":{"amount":%v,"of":["points"],"used":14,"reached":%v}}`, n, n <= 14)
	}
	l.asks()
	l.drain(modelReply("small", 2000, 0, "end"))
	second := l.asks()
	if n := l.drain(modelReply("small", 2000, 0, "end")); n != 0 || l.limits() != first(10)+" resting 1" {
		t.Fatalf("at the operator's limit: %d sent, %s", n, l.limits())
	}
	// The operator gives more, and starts the server again: it goes.
	l.reopen(func(o *Options) {
		u := usage
		u.Limit = amount(20)
		o.Usage = map[string]UsageOf{"model": u}
	})
	if got := l.limits(); got != first(20)+" resting 0" {
		t.Errorf("another limit of the operator's: %s", got)
	}
	if n := l.drain(modelReply("small", 1000, 0, "end")); n != 1 || l.waits(second) != "done  tried 1" {
		t.Errorf("started again with more: %d sent, %s", n, l.waits(second))
	}
	// Olga's own takes its place, and holds after a restart.
	l.set(ConnectionChange{Limits: map[string]*float64{"server": amount(21)}})
	third := l.asks()
	l.drain()
	l.reopen(nil)
	olgas := `{"server":{"amount":21,"of":["points"],"used":21,"reached":true,"set":{"by":"olga","kind":"person"}}}`
	if n := l.drain(modelReply("small", 1, 1, "end")); n != 0 || l.limits() != olgas+" resting 1" {
		t.Errorf("after a restart: %d sent, %s", n, l.limits())
	}
	// 100 points never turn into 100 tokens, nor into 100 of another cost:
	// only 21 are used, and the requests stop all the same.
	l.set(ConnectionChange{Limits: map[string]*float64{"server": amount(100)}})
	for name, change := range map[string]func(o *Options){
		"the cost is gone":        func(o *Options) { u := usage; u.Cost = nil; o.Usage = map[string]UsageOf{"model": u} },
		"the cost has a new name": func(o *Options) { u := pointsOf(); u.Cost.Name = "marks"; o.Usage = map[string]UsageOf{"model": u} },
		"nothing is counted":      func(o *Options) { o.Usage = nil },
	} {
		l.reopen(change)
		if n := l.drain(modelReply("small", 1, 1, "end")); n != 0 || l.waits(third) != "pending limit_reached tried 0" || !strings.Contains(l.limits(), `"amount":100,"of":["points"],"used":21,"reached":true`) {
			t.Errorf("%s: %d sent, %s, %s", name, n, l.waits(third), l.limits())
		}
	}
	// Taken away it holds no more, where nothing is counted too.
	l.reopen(func(o *Options) { o.Usage = nil })
	l.set(ConnectionChange{Limits: map[string]*float64{"server": nil}})
	if n := l.drain(modelReply("small", 1, 1, "end")); n != 1 || l.waits(third) != "done  tried 1" || l.limits() != "null resting 0" {
		t.Errorf("taken away: %d sent, %s, %s", n, l.waits(third), l.limits())
	}
	// And the operator's holds again.
	l.reopen(nil)
	if got := l.limits(); !strings.Contains(got, `{"server":{"amount":10,"of":["points"],"used":21,"reached":true}}`) {
		t.Errorf("the operator's again: %s", got)
	}
}

// Without a cost both limits are in the counts, those of the total.
func TestALimitInCounts(t *testing.T) {
	usage := pointsOf()
	usage.Cost, usage.Total = nil, []string{"written"}
	l := newLimited(t, usage)
	l.set(ConnectionChange{Limits: map[string]*float64{"server": amount(100)}})
	l.asks()
	l.drain(modelReply("small", 5000, 60, "end"))
	if got := l.limits(); got != `{"server":{"amount":100,"of":["written"],"used":60,"reached":false,"set":{"by":"olga","kind":"person"}}} resting 0` {
		t.Errorf("the limit in what is written: %s", got)
	}
	l.asks()
	l.drain(modelReply("small", 5000, 60, "end"))
	l.asks()
	if n := l.drain(modelReply("small", 1, 1, "end")); n != 0 {
		t.Errorf("at 120 of 100: %d sent", n)
	}
}

// An action that waits is due as soon as it goes over another connection.
func TestAWaitingActionDefinedAgain(t *testing.T) {
	l := newLimited(t, pointsOf())
	l.set(ConnectionChange{Limits: map[string]*float64{"server": amount(0)}})
	id := l.asks()
	if n := l.drain(modelReply("small", 1, 1, "end")); n != 0 {
		t.Fatalf("a limit of 0: %d sent", n)
	}
	other := strings.NewReplacer(`"connection": {"name": "model", "secrets": ["key"]}`, `"connection": {"name": "slack", "secrets": ["token"]}`,
		"https://model.example/ask", "https://slack.com/ask", `SECRET(\"key\")`, `SECRET(\"token\")`).Replace(askModel)
	if _, err := l.DefineAction(context.Background(), []byte(other), asSetup); err != nil {
		t.Fatal(err)
	}
	if n := l.drain(modelReply("small", 1, 1, "end")); n != 1 || l.waits(id) != "done  tried 1" {
		t.Errorf("over another connection: %d sent, %s", n, l.waits(id))
	}
}

// A limit raised between the look at it and the mark that the action
// waits leaves nothing waiting for the month to end.
func TestALimitRaisedWhileAnActionIsPutAside(t *testing.T) {
	l := newLimited(t, pointsOf())
	ctx := context.Background()
	l.set(ConnectionChange{Limits: map[string]*float64{"server": amount(0)}})
	id := l.asks()
	rows, err := l.Outbox(ctx, OutboxFilter{Class: "Note", DocID: id}, asSetup)
	if err != nil {
		t.Fatal(err)
	}
	refused := l.atLimit(ctx, l.now, "model", SecretsServer, true)
	if refused == nil {
		t.Fatal("a limit of 0 is not reached")
	}
	l.set(ConnectionChange{Limits: map[string]*float64{"server": amount(100)}})
	cut := strings.LastIndexByte(rows[0].Key, ':')
	row := &outboxRow{eventID: rows[0].Key[:cut], class: "Note", docID: id, action: "model.ask"}
	l.mu.Lock()
	err = l.rest(ctx, row, refused, l.now)
	l.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if n := l.drain(modelReply("small", 1, 1, "end")); n != 1 || l.waits(id) != "done  tried 1" {
		t.Errorf("raised meanwhile: %d sent, %s", n, l.waits(id))
	}
}

// What the month used is the same in memory as in the rows, whoever asks
// at once, and the first look, which reads the rows, counts no reply
// twice.
func TestTheMonthIsAddedUpOnce(t *testing.T) {
	l := newLimited(t, pointsOf())
	ctx := context.Background()
	l.set(ConnectionChange{Limits: map[string]*float64{"server": amount(1e9)}})
	const callers, each = 8, 12
	replies := make([]*fakeReply, callers*each)
	for i := range replies {
		replies[i] = modelReply("small", 1000, 0, "end")
	}
	l.net.script(replies...)
	var wg sync.WaitGroup
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range each {
				if out, err := l.TryAction(ctx, "model.ask", Values{"question": "?"}, olgaBoth); err != nil || !out.OK {
					t.Errorf("a trial: %+v %v", out, err)
				}
				if i%4 == 1 {
					// Forgotten, the month is read again while others add.
					l.month.mu.Lock()
					l.month.first, l.month.next = 0, 0
					l.month.mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()
	want := float64(7 * callers * each)
	if got, _, err := l.usedInMonth(ctx, l.now, "Model", SecretsServer, []string{"points"}, true); err != nil || got != want {
		t.Errorf("%v points in memory, want %v (%v)", got, want, err)
	}
	l.month.mu.Lock()
	l.month.first, l.month.next = 0, 0
	l.month.mu.Unlock()
	if got, _, err := l.usedInMonth(ctx, l.now, "model", SecretsServer, []string{"points"}, true); err != nil || got != want {
		t.Errorf("%v points in the rows, want %v (%v)", got, want, err)
	}
}

// The worker puts the work aside at the limit and takes it up when the
// limit is raised, with nobody running the queue by hand.
func TestTheWorkerGoesOnWhenALimitIsRaised(t *testing.T) {
	l := newLimited(t, pointsOf())
	l.set(ConnectionChange{Limits: map[string]*float64{"server": amount(0)}})
	ids := []string{l.asks(), l.asks(), l.asks(), l.asks(), l.asks(), l.asks()}
	l.net.script(modelReply("small", 1, 1, "end"), modelReply("small", 1, 1, "end"), modelReply("small", 1, 1, "end"), modelReply("small", 1, 1, "end"), modelReply("small", 1, 1, "end"), modelReply("small", 1, 1, "end"))
	l.reopen(func(o *Options) { o.Outbox.Manual = false })
	until := func(want string) {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		for {
			var got []string
			for _, id := range ids {
				got = append(got, l.waits(id))
			}
			if strings.Join(got, ",") == strings.TrimSuffix(strings.Repeat(want+",", len(ids)), ",") {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("they are %v, want each %s", got, want)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	until("pending limit_reached tried 0")
	if n := len(l.net.take()); n != 0 {
		t.Fatalf("%d requests at a limit of 0", n)
	}
	l.set(ConnectionChange{Limits: map[string]*float64{"server": amount(1000)}})
	until("done  tried 1")
}

// The month is the calendar's in the database's time zone, also where the
// clocks go forward at the midnight it begins.
func TestWhenAMonthBegins(t *testing.T) {
	for _, c := range []struct{ zone, now, begins string }{
		{"Europe/Warsaw", "2026-12-31T22:59:59Z", "2026-12-31T23:00:00Z"},
		{"Europe/Warsaw", "2026-12-31T23:00:00Z", "2027-01-31T23:00:00Z"},
		{"Europe/Warsaw", "2027-03-31T12:00:00Z", "2027-03-31T22:00:00Z"},
		{"America/Los_Angeles", "2027-02-01T07:59:59Z", "2027-02-01T08:00:00Z"},
		// In Asuncion the clocks went forward at the first midnight of
		// October 2017, to one o'clock.
		{"America/Asuncion", "2017-09-15T12:00:00Z", "2017-10-01T04:00:00Z"},
	} {
		zone, err := time.LoadLocation(c.zone)
		if err != nil {
			t.Fatal(err)
		}
		now, _ := time.Parse(time.RFC3339, c.now)
		s := &Store{zone: zone}
		first, next, begins := s.monthOf(now)
		if got := begins.UTC().Format(time.RFC3339); got != c.begins || s.dayIn(begins) != next || s.dayIn(begins.Add(-time.Second)) != next-1 || s.dayIn(now) < first || s.dayIn(now) >= next {
			t.Errorf("in %s the month of %s ends at %s, want %s", c.zone, c.now, got, c.begins)
		}
	}
}
