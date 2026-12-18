package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
)

// A list of inlets and actions says, for each secret a part reads, whether
// the process can read it now, and never its value (ADR-0126, item 1).
// The secret is asked for again at every list: one put into the folder
// while the server runs is there at the next one.
func TestSecretsThere(t *testing.T) {
	ctx := context.Background()
	var mu sync.Mutex
	vault := map[string]string{}
	secrets := func(_ context.Context, connection, name string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		if v, ok := vault[connection+"/"+name]; ok {
			return v, nil
		}
		return "", errors.New("no such secret")
	}
	put := func(key, value string) { mu.Lock(); vault[key] = value; mu.Unlock() }
	dump := func(x any) string { b, _ := json.Marshal(x); return string(b) }

	s := bankDatabase(t, Options{Inbound: true, Outbound: network(), Secrets: secrets})
	if _, err := s.DefineInlet(ctx, []byte(bankPaid), olgaBoth); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DefineAction(ctx, []byte(slackPost), asSetup); err != nil {
		t.Fatal(err)
	}
	inlet := func() []SecretSeen {
		for _, in := range s.Inlets() {
			if in.Name == "bank.paid" {
				one, _ := s.Inlet("bank.paid")
				if got, want := dump(one.SecretsThere), dump(in.SecretsThere); got != want {
					t.Errorf("get_inlet says %s, list_inlets %s", got, want)
				}
				return in.SecretsThere
			}
		}
		t.Fatal("bank.paid is not listed")
		return nil
	}
	action := func() []SecretSeen {
		for _, a := range s.Actions() {
			if a.Name == "slack.post" {
				one, _ := s.Action("slack.post")
				if got, want := dump(one.SecretsThere), dump(a.SecretsThere); got != want {
					t.Errorf("one action says %s, the catalogue %s", got, want)
				}
				return a.SecretsThere
			}
		}
		t.Fatal("slack.post is not listed")
		return nil
	}

	// Neither secret is there yet.
	if got := dump(inlet()); got != `[{"name":"signing_key","there":false}]` {
		t.Errorf("the inlet before its secret: %s", got)
	}
	if got := dump(action()); got != `[{"name":"token","there":false}]` {
		t.Errorf("the action before its secret: %s", got)
	}
	// An empty secret is not one.
	put("bank/signing_key", "")
	if got := dump(inlet()); got != `[{"name":"signing_key","there":false}]` {
		t.Errorf("the inlet with an empty secret: %s", got)
	}
	// Put in while the process runs: there at the next list.
	put("bank/signing_key", bankSecret)
	put("slack/token", "xoxb-the-token")
	if got := dump(inlet()); got != `[{"name":"signing_key","there":true}]` {
		t.Errorf("the inlet with its secret: %s", got)
	}
	if got := dump(action()); got != `[{"name":"token","there":true}]` {
		t.Errorf("the action with its secret: %s", got)
	}
	// The names stay as they were: a list of names on an action.
	if a, _ := s.Action("slack.post"); strings.Join(a.Secrets, ",") != "token" {
		t.Errorf("the action's secrets: %v", a.Secrets)
	}
	// No value in any answer.
	all, _ := json.Marshal(map[string]any{"inlets": s.Inlets(), "actions": s.Actions()})
	for _, value := range []string{bankSecret, "xoxb-the-token"} {
		if strings.Contains(string(all), value) {
			t.Errorf("a list holds the value of a secret: %s", all)
		}
	}
	// An action that reads no secret says nothing of secrets.
	for _, a := range s.Actions() {
		if len(a.Secrets) == 0 && a.SecretsThere != nil {
			t.Errorf("%s reads no secret but says %s", a.Name, dump(a.SecretsThere))
		}
	}
}
