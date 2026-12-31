package notify

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/fado"
	"github.com/FadoDB/fadodb/fado/outbound"
)

// A limit that is near or reached is told to each administrator once, on
// the first channel they keep on, and to nobody else (ADR-0147, items 6
// and 7).
func TestAdministratorsAreToldOfALimit(t *testing.T) {
	ctx := context.Background()
	defer func(wait time.Duration) { limitWait = wait }(limitWait)
	limitWait = 0
	now := func() time.Time { return time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC) }
	svc := newService(t, now)
	sender, err := outbound.Allow(outbound.Options{Hosts: []string{svc.host()}})
	if err != nil {
		t.Fatal(err)
	}
	post := &postbox{}
	tells := New(Options{Push: sender, Mail: post, Now: now})
	// Before the database is open there is nobody to tell.
	tells.limit(ctx, fado.LimitNews{Connections: []string{"model"}, Used: 1, Reached: true})
	db, err := fado.Open(filepath.Join(t.TempDir(), "limit.fado"), fado.Options{Users: true, Actions: tells.Actions(), PushServices: []string{svc.host()}, Now: now, Outbox: fado.OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tells.Serve(db)
	keepers := []string{fado.GroupAdministrators}
	olga := fado.As(fado.Principal{ID: "olga", Kind: fado.ActorPerson, System: keepers})
	for _, u := range []fado.User{
		{ID: "olga", Kind: fado.ActorPerson, System: keepers, Email: "olga@acme.example", Name: "Olga"},
		{ID: "piotr", Kind: fado.ActorPerson, System: keepers, Email: "piotr@acme.example", Name: "Piotr"},
		{ID: "gone", Kind: fado.ActorPerson, System: keepers, Email: "gone@acme.example"},
		{ID: "robot", Kind: fado.ActorAgent, System: keepers},
		{ID: "ann", Kind: fado.ActorPerson, Email: "ann@acme.example"},
	} {
		if _, err := db.CreateUser(ctx, u, olga); err != nil {
			t.Fatal(err)
		}
	}
	off := true
	if _, err := db.SetUser(ctx, "gone", fado.UserEdit{Disabled: &off}, olga); err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddPhone(ctx, svc.phone("olga"), "Olga's phone", olga); err != nil {
		t.Fatal(err)
	}
	near := fado.LimitNews{Connections: []string{"model", "search"}, Secrets: "server", Used: 0.837}
	const nearSays = "model and search have used 83% of the limit of this month | At the limit nothing more is sent over them until an administrator raises the limit or the next month begins."
	tells.limit(ctx, near)
	if phone, mail := svc.read("olga"), post.read(); phone != nearSays || mail != "piotr@acme.example (Piotr): "+nearSays {
		t.Errorf("near: the phone read %q and the mails were %q", phone, mail)
	}
	// The phone's service refuses, so Olga's mail is tried.
	svc.answers("olga", 400)
	reached := fado.LimitNews{Connections: []string{"model"}, Secrets: "server", Used: 1.02, Reached: true}
	const reachedSays = "model has reached the limit of this month | Nothing more is sent over it until an administrator raises the limit or the next month begins. What was asked waits."
	tells.limit(ctx, reached)
	if phone, mail := svc.read("olga"), post.read(); phone != "" || mail != "olga@acme.example (Olga): "+reachedSays+" ;; piotr@acme.example (Piotr): "+reachedSays {
		t.Errorf("reached: the phone read %q and the mails were %q", phone, mail)
	}
	// A mail service that is down is asked again a few times, and no more.
	post.answers(errors.New("down"))
	tells.limit(ctx, reached)
	post.answers(nil)
	if mail := post.read(); mail != "" {
		t.Errorf("a service that was down sent %q", mail)
	}
	// Limit itself does not hold up who calls it.
	svc.answers("olga", 0)
	tells.Limit(near)
	for i := 0; i < 200; i++ {
		if svc.read("olga") == nearSays {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("Limit told nobody")
}
