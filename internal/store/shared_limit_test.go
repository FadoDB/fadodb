package store

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// newSharing is a database with two connections that ask one model: a
// Note asks over model and a Chat over chat, with a secret each.
func newSharing(t *testing.T, usage map[string]UsageOf) *limited {
	t.Helper()
	l := newLimited(t, pointsOf())
	ctx := context.Background()
	l.net.connections["chat"] = []string{"model.example"}
	for _, v := range []*vault{l.server, l.own} {
		if err := v.put(ctx, "chat", "key", "k2"); err != nil {
			t.Fatal(err)
		}
	}
	chatAsk := strings.NewReplacer(`"name": "model.ask"`, `"name": "chat.ask"`, `{"name": "model", "secrets"`, `{"name": "chat", "secrets"`).Replace(askModel)
	if _, err := l.DefineAction(ctx, []byte(chatAsk), asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := l.defineOpen(ctx, []byte(strings.Replace(fmt.Sprintf(askingNote, "Chat", ""), "model.ask", "chat.ask", 1)), asSetup); err != nil {
		t.Fatal(err)
	}
	l.o.Lent = []string{"model", "chat"}
	l.count(usage)
	return l
}

// count starts the database again, with another usage in the settings.
func (l *limited) count(usage map[string]UsageOf) {
	l.t.Helper()
	l.o.Usage = usage
	l.reopen(nil)
}

// sets sets the limit for the server's secrets over a connection, nil to
// take it away.
func (l *limited) sets(connection, secrets string, n *float64) *ConnectionInfo {
	l.t.Helper()
	info, err := l.SetConnection(context.Background(), connection, ConnectionChange{Limits: map[string]*float64{secrets: n}}, olga)
	if err != nil {
		l.t.Fatal(err)
	}
	return info
}

// shown are the limits of both connections as an administrator lists
// them, each as whose, what is used of how much, a ! when it is reached,
// and how many actions wait.
func (l *limited) shown() string {
	l.t.Helper()
	list, err := l.Connections(context.Background(), olga)
	if err != nil {
		l.t.Fatal(err)
	}
	var out []string
	for _, c := range list {
		if c.Name != "model" && c.Name != "chat" {
			continue
		}
		text := c.Name
		if c.With != "" {
			text += " with " + c.With
		}
		for _, secrets := range []string{SecretsServer, SecretsOwn} {
			if n := c.Limits[secrets]; n != nil {
				text += fmt.Sprintf(" %s %v/%v", secrets, n.Used, n.Amount)
				if n.Reached {
					text += "!"
				}
			}
		}
		if c.Resting > 0 {
			text += fmt.Sprintf(" resting %d", c.Resting)
		}
		out = append(out, text)
	}
	return strings.Join(out, "; ")
}

func together() map[string]UsageOf {
	return map[string]UsageOf{"model": pointsOf(), "chat": {With: "Model"}}
}

// Two connections that are counted together stop together at the one
// limit, whichever it was set over, and go on when it is raised over
// either (ADR-0141, items 1 and 5 to 9).
func TestTwoConnectionsShareALimit(t *testing.T) {
	l := newSharing(t, together())
	ctx := context.Background()
	if got := l.shown(); got != "chat with model; model" {
		t.Errorf("before a limit: %s", got)
	}
	info := l.sets("chat", SecretsServer, amount(20))
	if info.Name != "chat" || info.With != "model" || info.Cost != "points" || strings.Join(info.Counts, " ") != "read written" || info.Limits["server"] == nil || info.Limits["server"].Set.By != "olga" {
		t.Errorf("the answer: %s", mustJSON(info))
	}
	// 19.5 points over the one leave room for a request over the other,
	// which passes the limit at the same rates.
	l.asks()
	if n := l.drain(modelReply("small", 2000, 500, "end")); n != 1 {
		t.Fatalf("%d sent over the model", n)
	}
	l.asksIn("Chat")
	if n := l.drain(modelReply("small", 1000, 0, "end")); n != 1 || l.shown() != "chat with model server 26.5/20!; model server 26.5/20!" {
		t.Fatalf("%d sent over the chat, %s", n, l.shown())
	}
	note, chat, second := l.asks(), l.asksIn("Chat"), l.asksIn("Chat")
	if n := l.drain(modelReply("small", 1, 1, "end")); n != 0 {
		t.Fatalf("%d sent at the limit", n)
	}
	if got := l.waits(note) + ", " + l.waitsIn("Chat", chat) + ", " + l.shown(); got != "pending limit_reached tried 0, pending limit_reached tried 0, chat with model server 26.5/20! resting 2; model server 26.5/20! resting 1" {
		t.Errorf("at the limit: %s", got)
	}
	rows, _ := l.Outbox(ctx, OutboxFilter{Class: "Chat", DocID: chat}, asSetup)
	if said := rows[0].ErrorMessage; !strings.HasPrefix(said, "the connections model and chat have reached the limit they share") || strings.ContainsAny(said, "0123456789") {
		t.Errorf("what the action that waits says: %s", said)
	}
	for _, action := range []string{"model.ask", "chat.ask"} {
		if out, err := l.TryAction(ctx, action, Values{"question": "?"}, olgaBoth); err != nil || out.OK || out.Code != CodeLimitReached {
			t.Errorf("a trial of %s at the limit: %+v %v", action, out, err)
		}
	}
	// What each used is told apart, as before.
	used, err := l.Usage(ctx, UsageAsk{By: []string{"connection"}}, olga)
	if got := string(mustJSON(used)); err != nil || got != `[{"by":{"connection":"chat"},"calls":1,"counts":{"points":7,"read":1000,"written":0}},{"by":{"connection":"model"},"calls":1,"counts":{"points":19.5,"read":2000,"written":500}}]` {
		t.Errorf("usage by connection: %s %v", got, err)
	}

	// Raised over either, both go on, as far as it goes.
	l.sets("model", SecretsServer, amount(27))
	if n := l.drain(modelReply("small", 1000, 0, "end"), modelReply("small", 1000, 0, "end"), modelReply("small", 1000, 0, "end")); n != 1 || l.shown() != "chat with model server 33.5/27! resting 1; model server 33.5/27! resting 1" && l.shown() != "chat with model server 33.5/27! resting 2; model server 33.5/27!" {
		t.Errorf("raised a little: %d sent, %s", n, l.shown())
	}
	l.sets("chat", SecretsServer, amount(1000))
	if n := l.drain(modelReply("small", 1000, 0, "end"), modelReply("small", 1000, 0, "end"), modelReply("small", 1000, 0, "end")); n != 2 || l.waits(note)+l.waitsIn("Chat", chat)+l.waitsIn("Chat", second) != "done  tried 1done  tried 1done  tried 1" {
		t.Errorf("raised: %d sent, %s", n, l.shown())
	}

	// What goes with the organisation's own secrets over one of them is no
	// use of the server's, and has a limit both share.
	if _, err := l.SetConnection(ctx, "chat", ConnectionChange{Secrets: SecretsOwn, Limits: map[string]*float64{"own": amount(500)}}, olga); err != nil {
		t.Fatal(err)
	}
	l.asksIn("Chat")
	if n := l.drain(modelReply("small", 400, 100, "end")); n != 1 || l.shown() != "chat with model server 47.5/1000 own 500/500!; model server 47.5/1000 own 500/500!" {
		t.Errorf("with the own secret: %d sent, %s", n, l.shown())
	}
	chat, note = l.asksIn("Chat"), l.asks()
	if n := l.drain(modelReply("small", 1000, 0, "end")); n != 1 || l.waits(note) != "done  tried 1" || l.waitsIn("Chat", chat) != "pending limit_reached tried 0" {
		t.Errorf("the own at its limit, the server's below it: %d sent, %s", n, l.shown())
	}
	// Taken away over the other, it goes.
	l.sets("model", SecretsOwn, nil)
	if n := l.drain(modelReply("small", 1, 1, "end")); n != 1 || l.waitsIn("Chat", chat) != "done  tried 1" || l.shown() != "chat with model server 54.5/1000; model server 54.5/1000" {
		t.Errorf("taken away: %d sent, %s", n, l.shown())
	}
}

// A limit of all is one change of the connection the others are counted
// with, and the same again over another of them is none (ADR-0141,
// item 6).
func TestALimitOfSeveralIsKeptOnce(t *testing.T) {
	l := newSharing(t, together())
	ctx := context.Background()
	kept := func() string {
		rows, err := l.db.QueryContext(ctx, "SELECT connection, detail FROM fado_connection_changes WHERE what = ? ORDER BY seq", ConnectionLimitSet)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var connection, detail string
			if err := rows.Scan(&connection, &detail); err != nil {
				t.Fatal(err)
			}
			out = append(out, connection+" "+detail)
		}
		return strings.Join(out, "\n")
	}
	l.sets("chat", SecretsServer, amount(20))
	l.sets("model", SecretsServer, amount(20))
	l.sets("chat", SecretsServer, amount(20))
	want := `model {"secrets":"server","limit":20,"of":["points"],"for":["model","chat"]}`
	if got := kept(); got != want {
		t.Errorf("one limit set three times: %s", got)
	}
	l.sets("chat", SecretsServer, nil)
	l.sets("model", SecretsServer, nil)
	if got := kept(); got != want+"\n"+`model {"secrets":"server","limit":null,"for":["model","chat"]}` {
		t.Errorf("taken away twice: %s", got)
	}
	// Where the server lends one of them alone, the limit for the own
	// secrets is still set over either; where it lends none, over neither.
	l.o.Lent = []string{"model"}
	l.reopen(nil)
	if info := l.sets("chat", SecretsOwn, amount(5)); info.Limits["own"] == nil || l.shown() != "chat with model own 0/5; model own 0/5" {
		t.Errorf("over the one that is not lent: %s", l.shown())
	}
	l.o.Lent = nil
	l.reopen(nil)
	if _, err := l.SetConnection(ctx, "chat", ConnectionChange{Limits: map[string]*float64{"own": amount(6)}}, olga); refusedAs(err) != "not_allowed /limits/own" {
		t.Errorf("a limit for secrets there are none of: %v", err)
	}
}

// Of limits set before the connections were counted together the lowest
// holds, with what the month had used, until a person sets one for all;
// and counted apart again, each has what was set last for it (ADR-0141,
// items 10 to 12).
func TestLimitsFromBeforeTheyWereCountedTogether(t *testing.T) {
	apart := map[string]UsageOf{"model": pointsOf(), "chat": pointsOf()}
	begin := func(t *testing.T) *limited {
		l := newSharing(t, apart)
		l.sets("model", SecretsServer, amount(500))
		l.sets("chat", SecretsServer, amount(50))
		l.asks()
		l.asksIn("Chat")
		if n := l.drain(modelReply("small", 1000, 0, "end"), modelReply("small", 1000, 0, "end")); n != 2 || l.shown() != "chat server 7/50; model server 7/500" {
			t.Fatalf("apart: %d sent, %s", n, l.shown())
		}
		l.count(together())
		if got := l.shown(); got != "chat with model server 14/50; model server 14/50" {
			t.Fatalf("together: %s", got)
		}
		return l
	}
	t.Run("set for all", func(t *testing.T) {
		l := begin(t)
		// Fourteen and 42 more are past the lower one, over either.
		l.asks()
		l.drain(modelReply("small", 6000, 0, "end"))
		note := l.asks()
		if n := l.drain(modelReply("small", 1, 1, "end")); n != 0 || l.shown() != "chat with model server 56/50!; model server 56/50! resting 1" {
			t.Errorf("past the lowest: %d sent, %s", n, l.shown())
		}
		// Raised for the one it was not set over, it is raised for both:
		// the 50 and the 500 are gone, also after a restart.
		l.sets("model", SecretsServer, amount(300))
		if n := l.drain(modelReply("small", 1000, 0, "end")); n != 1 || l.waits(note) != "done  tried 1" {
			t.Errorf("one for all: %d sent, %s", n, l.shown())
		}
		l.reopen(nil)
		if got := l.shown(); got != "chat with model server 63/300; model server 63/300" {
			t.Errorf("after a restart: %s", got)
		}
		l.count(apart)
		if got := l.shown(); got != "chat; model server 56/300" {
			t.Errorf("apart again: %s", got)
		}
		// One set over the other meanwhile is an older one again.
		l.sets("chat", SecretsServer, amount(40))
		l.count(together())
		if got := l.shown(); got != "chat with model server 63/40!; model server 63/40!" {
			t.Errorf("together again: %s", got)
		}
	})
	t.Run("the lowest one set again", func(t *testing.T) {
		l := begin(t)
		l.sets("chat", SecretsServer, amount(50))
		l.count(apart)
		if got := l.shown(); got != "chat; model server 7/50" {
			t.Errorf("apart again: %s", got)
		}
	})
	t.Run("nothing set for all", func(t *testing.T) {
		l := begin(t)
		l.count(apart)
		if got := l.shown(); got != "chat server 7/50; model server 7/500" {
			t.Errorf("apart again: %s", got)
		}
	})
	t.Run("taken away for all", func(t *testing.T) {
		l := begin(t)
		l.sets("model", SecretsServer, nil)
		if got := l.shown(); got != "chat with model; model" {
			t.Errorf("taken away: %s", got)
		}
		l.reopen(nil)
		if got := l.shown(); got != "chat with model; model" {
			t.Errorf("after a restart: %s", got)
		}
	})
	t.Run("beside the operator's", func(t *testing.T) {
		l := begin(t)
		l.sets("model", SecretsServer, nil)
		l.count(apart)
		l.sets("chat", SecretsServer, amount(50))
		first := together()
		usage := pointsOf()
		usage.Limit = amount(30)
		first["model"] = usage
		// Nobody gets more than the operator or a person allowed.
		l.count(first)
		if got := l.shown(); got != "chat with model server 14/30; model server 14/30" {
			t.Errorf("the operator's is the lower: %s", got)
		}
		*usage.Limit = 80
		l.count(first)
		if got := l.shown(); got != "chat with model server 14/50; model server 14/50" {
			t.Errorf("the person's is the lower: %s", got)
		}
		l.sets("chat", SecretsServer, nil)
		if got := l.shown(); got != "chat with model server 14/80; model server 14/80" {
			t.Errorf("taken away, the operator's holds: %s", got)
		}
		l.sets("chat", SecretsServer, amount(90))
		if got := l.shown(); got != "chat with model server 14/90; model server 14/90" {
			t.Errorf("a person's in its place: %s", got)
		}
	})
	t.Run("set in what is counted no more", func(t *testing.T) {
		usage := pointsOf()
		usage.Cost = nil
		l := newSharing(t, map[string]UsageOf{"model": pointsOf(), "chat": usage})
		l.sets("model", SecretsServer, amount(500))
		l.sets("chat", SecretsServer, amount(1_000_000))
		// A million tokens are neither more nor less than 500 points.
		l.count(together())
		note, chat := l.asks(), l.asksIn("Chat")
		if n := l.drain(modelReply("small", 1, 1, "end")); n != 0 || l.shown() != "chat with model server 0/1e+06! resting 1; model server 0/1e+06! resting 1" {
			t.Errorf("a limit in tokens beside one in points: %d sent, %s", n, l.shown())
		}
		rows, _ := l.Outbox(context.Background(), OutboxFilter{Class: "Note", DocID: note}, asSetup)
		if said := rows[0].ErrorMessage; !strings.Contains(said, "the limit of the connection chat for a month was set in what is counted no more, so nothing is sent over the connections model and chat until") {
			t.Errorf("what the action that waits says: %s", said)
		}
		l.sets("chat", SecretsServer, amount(500))
		if n := l.drain(modelReply("small", 1000, 0, "end"), modelReply("small", 1000, 0, "end")); n != 2 || l.waitsIn("Chat", chat) != "done  tried 1" || l.shown() != "chat with model server 14/500; model server 14/500" {
			t.Errorf("set again: %d sent, %s", n, l.shown())
		}
	})
}

// BenchmarkALimitOfSeveral is the look at the limit before a request,
// over a connection that is counted alone, with one more, and with nine.
func BenchmarkALimitOfSeveral(b *testing.B) {
	for _, n := range []int{1, 2, 10} {
		b.Run(fmt.Sprintf("connections=%d", n), func(b *testing.B) {
			usage := map[string]UsageOf{"model": pointsOf()}
			for i := 1; i < n; i++ {
				usage[fmt.Sprintf("chat%d", i)] = UsageOf{With: "model"}
			}
			s, err := Open(filepath.Join(b.TempDir(), "bench.fado"), Options{Usage: usage, Users: true})
			if err != nil {
				b.Fatal(err)
			}
			defer s.Close()
			ctx := context.Background()
			if _, err := s.CreateUser(ctx, User{ID: "olga", Kind: ActorPerson, System: []string{GroupAdministrators}}, machine); err != nil {
				b.Fatal(err)
			}
			if _, err := s.SetConnection(ctx, "model", ConnectionChange{Limits: map[string]*float64{"server": amount(500)}}, olga); err != nil {
				b.Fatal(err)
			}
			now := s.now()
			if e := s.atLimit(ctx, now, "model", SecretsServer, true); e != nil {
				b.Fatal(e)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if e := s.atLimit(ctx, now, "model", SecretsServer, true); e != nil {
					b.Fatal(e)
				}
			}
		})
	}
}
