package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/secret"
)

// vault holds secrets by "connection/name", as a directory of them does.
type vault struct {
	mu   sync.Mutex
	held map[string]string
}

func newVault(held map[string]string) *vault {
	v := &vault{held: map[string]string{}}
	for k, s := range held {
		v.held[k] = s
	}
	return v
}

func (v *vault) get(_ context.Context, connection, name string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if s, ok := v.held[strings.ToLower(connection+"/"+name)]; ok {
		return s, nil
	}
	return "", errors.New("the vault has no such secret")
}

func (v *vault) put(_ context.Context, connection, name, value string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.held[strings.ToLower(connection+"/"+name)] = value
	return nil
}

func (v *vault) drop(key string) { v.mu.Lock(); delete(v.held, key); v.mu.Unlock() }

func (v *vault) String() string { v.mu.Lock(); defer v.mu.Unlock(); return fmt.Sprint(v.held) }

func refusedAs(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code + " " + e.Path
	}
	return fmt.Sprint(err)
}

// A connection the operator lends has two sets of secrets, and an
// administrator says which its requests go with (ADR-0134, items 1 to 5):
// the operator's is never written over, and a request never turns from
// one to the other by itself.
func TestALentConnection(t *testing.T) {
	ctx := context.Background()
	net, server, own := network(), newVault(map[string]string{"slack/token": "the-operators", "books/key": "of-the-books"}), newVault(nil)
	o := Options{Outbound: net, Secrets: server.get, Lent: []string{"slack"}, OwnSecret: own.get, SetOwnSecret: own.put,
		// The operator gives it in the environment, which refuses a write.
		SetSecret: func(context.Context, string, string, string) error { return secret.ErrHeldInEnvironment }}
	s := bankDatabase(t, o)
	if _, err := s.DefineAction(ctx, []byte(slackPost), asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DefineAction(ctx, []byte(`{"name": "books.ping", "connection": {"name": "books", "secrets": ["key"]},
 "request": {"method": "GET", "url": "\"https://books.example/ping\"", "headers": {"X-Key": "SECRET(\"key\")"}}}`), asSetup); err != nil {
		t.Fatal(err)
	}
	// goesWith sends one request and answers the token it went with.
	goesWith := func(s *Store) string {
		t.Helper()
		net.script(&fakeReply{Body: json.RawMessage(`{"ok": "TRUE", "ts": "1"}`)})
		out, err := s.TryAction(ctx, "slack.post", Values{"channel": "#ops", "text": "hello"}, asSetup)
		if err != nil {
			t.Fatal(err)
		}
		sent := net.take()
		if !out.OK {
			if len(sent) != 0 {
				t.Errorf("it failed with %s after it was sent", out.Code)
			}
			net.replies = nil
			if !out.Retry {
				t.Errorf("a secret that is not there is no answer, to be asked again: %+v", out)
			}
			return out.Code + ": " + out.Message
		}
		return strings.TrimPrefix(sent[0].Headers[0].Value, "Bearer ")
	}
	listed := func(s *Store) string {
		t.Helper()
		list, err := s.Connections(ctx, olga)
		if err != nil {
			t.Fatal(err)
		}
		return string(mustJSON(list))
	}

	// Nobody chose yet: the server's, and the list says what is there.
	if got := goesWith(s); got != "the-operators" {
		t.Errorf("before anybody chose: %s", got)
	}
	const books = `{"name":"books","lent":false,"secrets":"server","secrets_there":[{"name":"key","there":true}]}`
	if got, want := listed(s), `[`+books+`,{"name":"slack","lent":true,"secrets":"server","secrets_there":[{"name":"token","there":true}],"own_there":[{"name":"token","there":false}]}]`; got != want {
		t.Errorf("the connections:\n%s\nwant\n%s", got, want)
	}

	// Who may, and what is refused.
	for name, c := range map[string]struct {
		by                  Option
		connection, secrets string
		want                string
	}{
		"a designer":                       {danUser, "slack", "own", "forbidden /system/administrators"},
		"a word that is neither":           {olga, "slack", "mine", "not_in_values /secrets"},
		"a connection nothing names":       {olga, "teams", "own", "unknown_connection /connection"},
		"a connection that is not lent":    {olga, "books", "own", "not_allowed /connection"},
		"own ones that are not set":        {olga, "slack", "own", "secret_unavailable /secrets"},
		"the server's, of one not lent":    {olga, "books", "server", "not_allowed /connection"},
		"own ones that are not set, again": {olga, "SLACK", "own", "secret_unavailable /secrets"},
	} {
		if _, err := s.SetConnection(ctx, c.connection, ConnectionChange{Secrets: c.secrets}, c.by); refusedAs(err) != c.want {
			t.Errorf("%s: want %s, got %v", name, c.want, err)
		}
	}
	if _, err := s.Connections(ctx, danUser); refusedAs(err) != "forbidden /system/administrators" {
		t.Errorf("a designer lists the connections: %v", err)
	}
	if _, err := s.SetConnection(ctx, "slack", ConnectionChange{Secrets: "server"}, olga, At(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))); refusedAs(err) != "not_allowed " {
		t.Errorf("a choice at a moment: %v", err)
	}

	// The organisation's own is set beside the operator's, though that
	// one is in the environment, and changes nothing until it is chosen.
	if err := s.SetSecret(ctx, "slack", "token", "our-own", olga); err != nil {
		t.Fatal(err)
	}
	if own.String() != "map[slack/token:our-own]" || server.String() != "map[books/key:of-the-books slack/token:the-operators]" {
		t.Errorf("own %v, the server's %v", own, server)
	}
	if got := goesWith(s); got != "the-operators" {
		t.Errorf("set and not chosen: %s", got)
	}
	// On a connection that is not lent it is the server's, as ever.
	if err := s.SetSecret(ctx, "books", "key", "x", olga); refusedAs(err) != "conflict /secret" {
		t.Errorf("a secret of a connection that is not lent: %v", err)
	}

	// Chosen, by the name in any case: the next request goes with it.
	info, err := s.SetConnection(ctx, "Slack", ConnectionChange{Secrets: "own"}, olga)
	if err != nil {
		t.Fatal(err)
	}
	if info.Chosen == nil || info.Chosen.At < start.Unix() || info.Chosen.At > start.Unix()+3600 {
		t.Fatalf("chosen when: %+v", info.Chosen)
	}
	if got, want := string(mustJSON(info)), `{"name":"slack","lent":true,"secrets":"own","chosen":{"by":"olga","kind":"person","at":`+fmt.Sprint(info.Chosen.At)+`},"secrets_there":[{"name":"token","there":true}],"own_there":[{"name":"token","there":true}]}`; got != want {
		t.Errorf("the answer:\n%s\nwant\n%s", got, want)
	}
	if got := goesWith(s); got != "our-own" {
		t.Errorf("chosen: %s", got)
	}
	// Chosen again it is no change.
	if _, err := s.SetConnection(ctx, "slack", ConnectionChange{Secrets: "own"}, olga); err != nil {
		t.Fatal(err)
	}
	var changes int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM fado_connection_changes WHERE what = 'secrets_used'").Scan(&changes); err != nil || changes != 1 {
		t.Errorf("%d changes, %v", changes, err)
	}
	// An action defined again with the name in other letters is on the
	// same connection: it does not turn to the operator's.
	net.connections["Slack"] = net.connections["slack"]
	if _, err := s.DefineAction(ctx, []byte(strings.Replace(slackPost, `{"name": "slack", "secrets"`, `{"name": "Slack", "secrets"`, 1)), asSetup); err != nil {
		t.Fatal(err)
	}
	if got := goesWith(s); got != "our-own" {
		t.Errorf("the connection in other letters: %s", got)
	}

	// The own one gone, the action fails and says so. It never goes with
	// the operator's.
	own.drop("slack/token")
	if got := goesWith(s); !strings.HasPrefix(got, "secret_unavailable: ") {
		t.Errorf("the own secret gone: %s", got)
	}
	if got := listed(s); !strings.Contains(got, `"secrets":"own"`) || !strings.Contains(got, `"secrets_there":[{"name":"token","there":false}]`) {
		t.Errorf("the own secret gone, listed: %s", got)
	}
	if a, _ := s.Action("slack.post"); a.SecretsThere[0].There {
		t.Error("the action says its secret is there, and it is the operator's")
	}
	_ = own.put(ctx, "slack", "token", "our-own")

	// Back to the server's, and to the own ones again.
	if _, err := s.SetConnection(ctx, "slack", ConnectionChange{Secrets: "server"}, olga); err != nil {
		t.Fatal(err)
	}
	if got := goesWith(s); got != "the-operators" {
		t.Errorf("back to the server's: %s", got)
	}
	if _, err := s.SetConnection(ctx, "slack", ConnectionChange{Secrets: "own"}, olga); err != nil {
		t.Fatal(err)
	}

	// Opened again, it is as it was chosen; and so it is when the
	// operator lends the connection no more, or when the program can read
	// no own secret: then it fails.
	path := s.path
	reopen := func(o Options) *Store {
		t.Helper()
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		o.Users, o.Outbox.Manual, o.Now = true, true, (&clock{now: start}).Now
		var err error
		if s, err = Open(path, o); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	if got := goesWith(reopen(o)); got != "our-own" {
		t.Errorf("opened again: %s", got)
	}
	o.Lent = nil
	if got := goesWith(reopen(o)); got != "our-own" {
		t.Errorf("lent no more: %s", got)
	}
	if err := s.SetSecret(ctx, "slack", "token", "our-newer", olga); err != nil || goesWith(s) != "our-newer" {
		t.Errorf("a secret set on one lent no more: %v, %v", err, own)
	}
	if _, err := s.SetConnection(ctx, "slack", ConnectionChange{Secrets: "server"}, olga); refusedAs(err) != "not_allowed /connection" {
		t.Errorf("a choice on one lent no more: %v", err)
	}
	o.OwnSecret, o.SetOwnSecret = nil, nil
	if got := goesWith(reopen(o)); !strings.HasPrefix(got, "secret_unavailable: ") {
		t.Errorf("a program that reads no own secret: %s", got)
	}
	if err := s.SetSecret(ctx, "slack", "token", "x", olga); refusedAs(err) != "not_supported /connection" {
		t.Errorf("a program that writes no own secret: %v", err)
	}
	// No answer and no change holds a secret.
	rows, err := s.db.QueryContext(ctx, "SELECT detail FROM fado_connection_changes ORDER BY seq")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var details []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			t.Fatal(err)
		}
		details = append(details, d)
	}
	if got, want := strings.Join(details, " "), `{"secret":"token","secrets":"own"} {"secrets":"own"} {"secrets":"server"} {"secrets":"own"} {"secret":"token","secrets":"own"}`; got != want {
		t.Errorf("the changes: %s\nwant %s", got, want)
	}
}

// The proof of an inlet is made with the secrets its connection goes
// with, as a request is.
func TestAnInletOnALentConnection(t *testing.T) {
	ctx := context.Background()
	server, own := newVault(map[string]string{"bank/signing_key": "of-another"}), newVault(nil)
	s := bankDatabase(t, Options{Inbound: true, Secrets: server.get, Lent: []string{"bank"}, OwnSecret: own.get, SetOwnSecret: own.put})
	if _, err := s.DefineInlet(ctx, []byte(bankPaid), olgaBoth); err != nil {
		t.Fatal(err)
	}
	m := signed(`{"id": "n-1", "type": "ping"}`, start)
	if _, err := s.Receive(ctx, "bank.paid", m); !errors.Is(err, ErrNotProven) {
		t.Errorf("proven with the server's secret: %v", err)
	}
	if err := s.SetSecret(ctx, "bank", "signing_key", bankSecret, olga); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetConnection(ctx, "bank", ConnectionChange{Secrets: "own"}, olga); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Receive(ctx, "bank.paid", m); errors.Is(err, ErrNotProven) || refusedAs(err) == "secret_unavailable " {
		t.Errorf("proven with the own secret: %v", err)
	}
}

// What a program says is lent and counted is checked before the database
// is opened.
func TestWhatIsLentAndCountedIsChecked(t *testing.T) {
	v := newVault(nil)
	counts := map[string]string{"tokens": "usage.tokens"}
	many := map[string]string{}
	for i := range maxUsageCounts + 1 {
		many[fmt.Sprintf("n%d", i)] = "n"
	}
	for name, c := range map[string]struct {
		o    Options
		want string
	}{
		"lent with no way to read an own one": {Options{Lent: []string{"slack"}}, "give OwnSecret and SetOwnSecret with Lent"},
		"lent under a name that is none":      {Options{Lent: []string{".own"}, OwnSecret: v.get, SetOwnSecret: v.put}, "which no definition can name"},
		"counted under a name that is none":   {Options{Usage: map[string]UsageOf{"a b": {Counts: counts}}}, "which no definition can name"},
		"counted twice":                       {Options{Usage: map[string]UsageOf{"slack": {Counts: counts}, "Slack": {Counts: counts}}}, "twice"},
		"nothing to count":                    {Options{Usage: map[string]UsageOf{"slack": {What: "model"}}}, "counts 0 numbers"},
		"too much to count":                   {Options{Usage: map[string]UsageOf{"slack": {Counts: many}}}, "counts 21 numbers"},
		"a number with no name":               {Options{Usage: map[string]UsageOf{"slack": {Counts: map[string]string{"tokens in": "n"}}}}, `counts "tokens in"`},
		"a number twice":                      {Options{Usage: map[string]UsageOf{"slack": {Counts: map[string]string{"n": "n", "N": "n"}}}}, "twice"},
		"a path that is none":                 {Options{Usage: map[string]UsageOf{"slack": {Counts: map[string]string{"n": "usage..n"}}}}, `"usage..n", which is no path`},
		"counted with one that is not":        {Options{Usage: map[string]UsageOf{"slack": {With: "model"}}}, `with of the usage of slack is "model", whose replies are not counted`},
		"counted with itself":                 {Options{Usage: map[string]UsageOf{"slack": {With: "Slack"}}}, "is slack itself"},
		"counted with one counted with one":   {Options{Usage: map[string]UsageOf{"model": {Counts: counts}, "chat": {With: "model"}, "slack": {With: "chat"}}}, "with of the usage of slack is chat, which is counted with another itself"},
		"counted with each other":             {Options{Usage: map[string]UsageOf{"chat": {With: "slack"}, "slack": {With: "chat"}}}, "which is counted with another itself"},
		"counted with one, and its own way":   {Options{Usage: map[string]UsageOf{"model": {Counts: counts}, "slack": {With: "model", Counts: counts}}}, "the usage of slack is with model and says more"},
		"counted with one, and with a limit":  {Options{Usage: map[string]UsageOf{"model": {Counts: counts}, "slack": {With: "model", Limit: amount(1)}}}, "the usage of slack is with model and says more"},
		"what at a path that is none":         {Options{Usage: map[string]UsageOf{"slack": {What: ".", Counts: counts}}}, `".", which is no path`},
	} {
		s, err := Open(t.TempDir()+"/x.fado", c.o)
		if err == nil {
			s.Close()
		}
		if refusedAs(err) != "bad_value " || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want bad_value with %q, got %v", name, c.want, err)
		}
	}
}
