package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/secret"
)

// set_secret writes a secret of a connection a definition names, through
// the host program, for an administrator; the database keeps who set it
// and when, never the value (ADR-0126, item 2).
func TestSetSecret(t *testing.T) {
	ctx := context.Background()
	var mu sync.Mutex
	vault := map[string]string{}
	held := map[string]bool{"bank/env_key": true}
	find := func(_ context.Context, connection, name string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		if v, ok := vault[connection+"/"+name]; ok {
			return v, nil
		}
		return "", errors.New("no such secret")
	}
	set := func(_ context.Context, connection, name, value string) error {
		mu.Lock()
		defer mu.Unlock()
		if held[connection+"/"+name] {
			return fmt.Errorf("the server's: %w", secret.ErrHeldInEnvironment)
		}
		if connection == "bank" && name == "broken" {
			return errors.New("the disk is full")
		}
		vault[connection+"/"+name] = value
		return nil
	}
	s := bankDatabase(t, Options{Inbound: true, Secrets: find, SetSecret: set})
	if _, err := s.DefineInlet(ctx, []byte(bankPaid), olgaBoth); err != nil {
		t.Fatal(err)
	}
	code := func(err error) string {
		var e *Error
		if errors.As(err, &e) {
			return e.Code + " " + e.Path
		}
		return fmt.Sprint(err)
	}
	for name, tc := range map[string]struct {
		by                        Option
		connection, secret, value string
		want                      string
	}{
		"a designer":                   {As(Principal{ID: "dan", Kind: ActorPerson, System: []string{GroupDesigners}}), "bank", "signing_key", "x", "forbidden /system/administrators"},
		"a member of finance":          {annFin, "bank", "signing_key", "x", "forbidden /system/administrators"},
		"a connection nothing names":   {olgaBoth, "slack", "token", "x", "unknown_connection /connection"},
		"no value":                     {olgaBoth, "bank", "signing_key", "", "required /value"},
		"a name that is none":          {olgaBoth, "bank", "../key", "x", "bad_value /secret"},
		"a connection that is none":    {olgaBoth, "../bank", "key", "x", "bad_value /connection"},
		"too long":                     {olgaBoth, "bank", "signing_key", strings.Repeat("x", secret.Max+1), "out_of_range /value"},
		"held in the environment":      {olgaBoth, "bank", "env_key", "x", "conflict /secret"},
		"a secret that is not written": {olgaBoth, "bank", "broken", "x", "storage /secret"},
	} {
		if got := code(s.SetSecret(ctx, tc.connection, tc.secret, tc.value, tc.by)); got != tc.want {
			t.Errorf("%s: want %s, got %s", name, tc.want, got)
		}
	}
	// Refused, it wrote nothing and kept no change.
	changes := func() []string {
		rows, err := s.db.QueryContext(ctx, "SELECT connection, what, by_id, by_kind, detail FROM fado_connection_changes ORDER BY seq")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var c, w, by, kind, detail string
			if err := rows.Scan(&c, &w, &by, &kind, &detail); err != nil {
				t.Fatal(err)
			}
			out = append(out, strings.Join([]string{c, w, by, kind, detail}, "|"))
		}
		return out
	}
	if got := changes(); len(got) != 0 || len(vault) != 0 {
		t.Errorf("refusals left %v and %v", got, vault)
	}
	// An administrator sets it, by the connection's name in any case: it
	// is kept under the name the definition gives, and the inlet now
	// reads it.
	if err := s.SetSecret(ctx, "BANK", "signing_key", bankSecret, olgaBoth); err != nil {
		t.Fatal(err)
	}
	if vault["bank/signing_key"] != bankSecret {
		t.Errorf("the vault holds %v", vault)
	}
	if in, _ := s.Inlet("bank.paid"); len(in.SecretsThere) != 1 || !in.SecretsThere[0].There {
		t.Errorf("the inlet says %+v", in.SecretsThere)
	}
	if got := strings.Join(changes(), "\n"); got != `bank|secret_set|olga|person|{"secret":"signing_key"}` {
		t.Errorf("the changes of the connection: %s", got)
	}
	// Set again, in place of the old one: a second change, no value in either.
	if err := s.SetSecret(ctx, "bank", "signing_key", "whsec_the_new_one", olgaBoth); err != nil {
		t.Fatal(err)
	}
	if got := changes(); len(got) != 2 || strings.Contains(strings.Join(got, ""), "whsec") {
		t.Errorf("the changes after a second set: %v", got)
	}
	// A preview at a moment sets nothing.
	if got := code(s.SetSecret(ctx, "bank", "signing_key", "x", olgaBoth, At(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)))); got != "not_allowed " {
		t.Errorf("set_secret at a moment: %s", got)
	}

	// A process that writes no secret refuses it, and so does one that
	// keeps no users, where nobody is an administrator.
	plain := bankDatabase(t, Options{Inbound: true, Secrets: find})
	if _, err := plain.DefineInlet(ctx, []byte(bankPaid), olgaBoth); err != nil {
		t.Fatal(err)
	}
	if got := code(plain.SetSecret(ctx, "bank", "signing_key", "x", olgaBoth)); got != "not_supported " {
		t.Errorf("a process without SetSecret: %s", got)
	}
}
