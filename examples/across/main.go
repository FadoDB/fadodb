// Command across is the program of the manual's guide "Run one process
// across other systems" (docs/manual/guides/run-a-process-across-systems.md):
// an agent files an order and confirms it, and the order then goes
// through four systems of other people. FadoDB asks the ERP for the
// customer's credit, sends the order to the factory, asks the carrier to
// collect it, and takes what the factory, the carrier and the bank say
// when they are ready, days and weeks later.
//
// The program plays the four systems itself, under a clock of its own,
// so that it runs anywhere and every step shows. Nothing goes over a
// network: what the engine would send is handed to the type outside,
// and what the systems would send comes in through Receive.
//
//	go run ./examples/across
package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/FadoDB/fadodb/fado"
)

// The definitions the guide shows: three actions, three inlets and the
// class of an order. They are data, stored in the database.
//
//go:embed definitions/*.json
var definitions embed.FS

// The secrets of the four connections. A program in service reads them
// from a vault or from files beside the server, never from its source.
var secrets = map[string]string{
	"erp/token":           "the token of the ERP",
	"factory/key":         "the key Acme has at the factory",
	"factory/inbound_key": "the key the factory has at Acme",
	"carrier/key":         "the key Acme has at the carrier",
	"carrier/inbound_key": "the key the carrier has at Acme",
	"bank/signing_key":    "the key the bank signs with",
}

// outside is the world outside the database, as far as the engine asks
// it: the ERP, the factory and the carrier. A program in service gives
// Options.Outbound a sender of package fado/outbound, which calls only
// the hosts the program lists; this one answers in the program.
type outside struct {
	tell  func(format string, args ...any)
	quiet int               // how often the carrier still gives no answer
	keys  map[string]string // the Idempotency-Key of the last request to each address
}

// Check lets every request of a known connection through.
func (o *outside) Check(connection, url string) error { return nil }

// Send answers one request as the system at its address would, and
// tells what was asked and what was answered.
func (o *outside) Send(_ context.Context, req *fado.OutboundRequest) (*fado.OutboundReply, error) {
	asked := "out  " + req.Method + " " + strings.TrimPrefix(req.URL, "https://")
	if len(req.Body) > 0 {
		asked += " " + string(req.Body)
	}
	for _, h := range req.Headers {
		if h.Name != "Idempotency-Key" {
			continue
		}
		if o.keys[req.URL] == h.Value {
			asked += ", with the key of the first attempt"
		}
		o.keys[req.URL] = h.Value
	}
	o.tell(asked)
	reply := func(status int, body string) (*fado.OutboundReply, error) {
		o.tell("in   %d %s", status, body)
		return &fado.OutboundReply{Status: status, Body: []byte(body)}, nil
	}
	// shows says whether the request carries the secret its system asks
	// for; a system answers nobody else.
	shows := func(header, value string) bool {
		for _, h := range req.Headers {
			if h.Name == header && h.Value == value {
				return true
			}
		}
		return false
	}
	switch {
	case strings.HasPrefix(req.URL, "https://erp.acme.example/") && shows("Authorization", "Bearer "+secrets["erp/token"]):
		return reply(200, `{"free": "12000.00", "currency": "EUR"}`)
	case strings.HasPrefix(req.URL, "https://factory.example/") && shows("X-Api-Key", secrets["factory/key"]):
		return reply(201, `{"job": "J-5512"}`)
	case strings.HasPrefix(req.URL, "https://api.carrier.example/") && shows("Authorization", "Key "+secrets["carrier/key"]):
		if o.quiet > 0 {
			// An error is no answer: the engine asks again later.
			o.quiet--
			o.tell("no answer")
			return nil, errors.New("the carrier gives no answer")
		}
		return reply(200, `{"tracking": "TRK-7731"}`)
	}
	return reply(401, `{}`)
}

// stamp writes a moment as the story tells it.
func stamp(t time.Time) string { return t.Format("_2 Jan 15:04") }

// answer says how a command was answered.
func answer(err error) string {
	var refusal *fado.Error
	switch {
	case err == nil:
		return "allowed"
	case errors.As(err, &refusal) && refusal.Path != "":
		return refusal.Code + " at " + refusal.Path
	}
	return fado.ErrorCode(err)
}

func main() {
	dir, err := os.MkdirTemp("", "fadodb-across")
	if err == nil {
		defer os.RemoveAll(dir)
		err = run(os.Stdout, dir)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run plays the story of the guide in a database under dir.
func run(w io.Writer, dir string) error {
	ctx := context.Background()
	clock := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)

	// tell writes one line of the story; the first line of a moment of
	// the clock carries the moment. step begins a new step, which carries
	// it always.
	var told time.Time
	tell := func(format string, args ...any) {
		at := ""
		if !clock.Equal(told) {
			at, told = stamp(clock), clock
		}
		fmt.Fprintf(w, "%-12s  %s\n", at, fmt.Sprintf(format, args...))
	}
	step := func(format string, args ...any) {
		told = time.Time{}
		tell(format, args...)
	}
	world := &outside{tell: tell, quiet: 2, keys: map[string]string{}}

	// Manual keeps the worker from starting, so that the program runs
	// the queue itself, with Drain, at the moments of its clock, and
	// Backoff makes the first wait a minute. A program in service leaves
	// both out.
	open := func() (*fado.DB, error) {
		return fado.Open(filepath.Join(dir, "orders.fado"), fado.Options{
			Users:    true,
			Inbound:  true,
			Outbound: world,
			Secrets: func(_ context.Context, connection, name string) (string, error) {
				return secrets[connection+"/"+name], nil
			},
			Now:    func() time.Time { return clock },
			Outbox: fado.OutboxOptions{Manual: true, Backoff: time.Minute},
		})
	}
	db, err := open()
	if err != nil {
		return err
	}
	defer func() { db.Close() }()

	// The people, the agent and the three systems that write in. Olga
	// keeps the database, and the program makes her its first user.
	program := fado.As(fado.Principal{System: []string{fado.GroupAdministrators}})
	as := map[string]fado.Option{}
	for _, u := range []fado.User{
		{ID: "olga", Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators, fado.GroupDesigners}},
		{ID: "ann", Kind: fado.ActorPerson, Groups: []string{"sales"}},
		{ID: "agent-7", Kind: fado.ActorAgent, Groups: []string{"sales"}},
		{ID: "factory-in", Kind: fado.ActorService, Groups: []string{"factory"}},
		{ID: "carrier-in", Kind: fado.ActorService, Groups: []string{"carrier"}},
		{ID: "bank-in", Kind: fado.ActorService, Groups: []string{"bank"}},
	} {
		if _, err := db.CreateUser(ctx, u, program); err != nil {
			return err
		}
		as[u.ID] = fado.As(fado.Principal{ID: u.ID, Kind: u.Kind, Groups: u.Groups, System: u.System})
	}
	olga, ann, agent := as["olga"], as["ann"], as["agent-7"]

	// Olga stores the definitions: the actions, then the class whose
	// rules call them, then the inlets that move its documents.
	for _, d := range []struct {
		name  string
		store func([]byte) error
	}{
		{"erp.credit", func(d []byte) error { _, err := db.DefineAction(ctx, d, olga); return err }},
		{"factory.order", func(d []byte) error { _, err := db.DefineAction(ctx, d, olga); return err }},
		{"carrier.book", func(d []byte) error { _, err := db.DefineAction(ctx, d, olga); return err }},
		{"order", func(d []byte) error { _, err := db.DefineClass(ctx, d, olga); return err }},
		{"factory.ready", func(d []byte) error { _, err := db.DefineInlet(ctx, d, olga); return err }},
		{"carrier.collected", func(d []byte) error { _, err := db.DefineInlet(ctx, d, olga); return err }},
		{"bank.paid", func(d []byte) error { _, err := db.DefineInlet(ctx, d, olga); return err }},
	} {
		data, err := definitions.ReadFile("definitions/" + d.name + ".json")
		if err == nil {
			err = d.store(data)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", d.name, err)
		}
	}

	// drain runs what is due in the queue at the moment of the clock:
	// the requests that wait, and the times of documents that have come.
	drain := func() error {
		_, err := db.Drain(ctx, olga)
		return err
	}
	// stands tells where an order stands, as Ann reads it, with the
	// variables the step filled.
	stands := func(id string, filled ...string) (*fado.Document, error) {
		doc, err := db.Get(ctx, "Order", id, ann)
		if err != nil {
			return nil, err
		}
		line := "the order is " + doc.State
		for _, name := range filled {
			line += fmt.Sprintf(", %s %v", name, doc.Values[name])
		}
		tell("%s", line)
		return doc, nil
	}
	// receive hands the database a message, as the server does with one
	// that is sent to /v1/in/ and the name of the inlet.
	receive := func(who, inlet, proof, proves, body string) error {
		message := &fado.Message{Headers: map[string]string{"Content-Type": "application/json", proof: proves}, Body: []byte(body)}
		receipt, err := db.Receive(ctx, inlet, message)
		if err != nil {
			return fmt.Errorf("%s: %w", inlet, err)
		}
		step("%s writes to the inlet %s, and is taken as %s", who, inlet, receipt.As)
		tell("in   %s", body)
		return nil
	}

	// 2 December, 09:00. The agent files the order a customer sent, and
	// the rule on create asks the ERP for the customer's credit.
	const id = "ORD-204"
	values := fado.Values{"customer": "Borg", "item": "oak desk", "qty": 4, "total": "4800.00 EUR"}
	if _, err := db.Create(ctx, "Order", values, agent, fado.WithID(id)); err != nil {
		return err
	}
	step("agent-7 files the order %s: 4 oak desks for Borg, 4,800.00 EUR", id)
	if err := drain(); err != nil {
		return err
	}
	if _, err := stands(id, "credit_free"); err != nil {
		return err
	}

	// The answer is in the order, and the agent confirms it: an agent
	// may, up to 5,000.00 EUR. Entering confirmed sends it to the factory.
	if _, err := db.Transition(ctx, "Order", id, "confirm", nil, agent); err != nil {
		return err
	}
	step("agent-7 confirms it")
	if err := drain(); err != nil {
		return err
	}
	if _, err := stands(id, "job"); err != nil {
		return err
	}

	// The order waits for the factory. Nothing of it is held in the
	// program: the program closes the database, and opens it nine days
	// later.
	if err := db.Close(); err != nil {
		return err
	}
	tell("the program closes the database")

	// 11 December, 14:20. The factory says the desks are made. Entering
	// made asks the carrier, which gives no answer at 14:20 and at
	// 14:21, and answers at 14:23.
	clock = time.Date(2026, 12, 11, 14, 20, 0, 0, time.UTC)
	if db, err = open(); err != nil {
		return err
	}
	step("the program opens the database again, nine days later")
	if err := receive("the factory", "factory.ready", "X-Api-Key", secrets["factory/inbound_key"],
		`{"event": "job.ready", "job": "J-5512", "order": "ORD-204"}`); err != nil {
		return err
	}
	for _, wait := range []time.Duration{0, time.Minute, 2 * time.Minute} {
		clock = clock.Add(wait)
		if err := drain(); err != nil {
			return err
		}
	}
	if _, err := stands(id, "tracking"); err != nil {
		return err
	}

	// 12 December, 08:05. The carrier says it has the desks.
	clock = time.Date(2026, 12, 12, 8, 5, 0, 0, time.UTC)
	if err := receive("the carrier", "carrier.collected", "Authorization", "Key "+secrets["carrier/inbound_key"],
		`{"status": "collected", "tracking": "TRK-7731", "reference": "ORD-204"}`); err != nil {
		return err
	}
	if _, err := stands(id); err != nil {
		return err
	}

	// 26 December, 08:05. Fourteen days in shipped and no payment: the
	// time of the transition remind has come, and the queue's run takes
	// it. Nobody asked for it.
	clock = time.Date(2026, 12, 26, 8, 5, 0, 0, time.UTC)
	if err := drain(); err != nil {
		return err
	}
	step("fourteen days in shipped: the order's own time moves it")
	if _, err := stands(id, "reminders"); err != nil {
		return err
	}

	// 2 January, 10:31. The bank says the money has come, in a message
	// it signs with the moment it sends it. It sends the message twice.
	clock = time.Date(2027, 1, 2, 10, 31, 0, 0, time.UTC)
	const paid = `{"id": "ntc_8841", "type": "payment.received", "payment": {"reference": "ORD-204", "booked": "2027-01-02"}}`
	at := strconv.FormatInt(clock.Unix(), 10)
	signature := "t=" + at + ",v1=" + fado.Sign(secrets["bank/signing_key"], at, []byte(paid))
	if err := receive("the bank", "bank.paid", "Bank-Signature", signature, paid); err != nil {
		return err
	}
	once, err := stands(id, "paid_on")
	if err != nil {
		return err
	}
	if _, err := db.Receive(ctx, "bank.paid", &fado.Message{Headers: map[string]string{"Bank-Signature": signature}, Body: []byte(paid)}); err != nil {
		return err
	}
	twice, err := db.Get(ctx, "Order", id, ann)
	if err != nil {
		return err
	}
	tell("the bank sends the message again: the order is at version %d, as it was at %d", twice.Version, once.Version)

	// The log of the order: what happened, when, and who caused it.
	events, err := db.Events(ctx, "Order", id, ann)
	if err != nil {
		return err
	}
	fmt.Fprintln(w, "\nthe log of the order:")
	for _, e := range events {
		line := fmt.Sprintf("  %-12s  %-25s %s, %s", stamp(time.Unix(e.TS, 0).UTC()), strings.TrimSpace(e.Kind+" "+e.Name), e.ActorID, e.ActorKind)
		if e.Origin == "timer" {
			line += ", by its time"
		}
		fmt.Fprintln(w, line)
	}

	// What an agent may not do alone: a second order, of 9,600.00 EUR.
	const large = "ORD-205"
	values = fado.Values{"customer": "Borg", "item": "oak desk", "qty": 8, "total": "9600.00 EUR"}
	if _, err := db.Create(ctx, "Order", values, agent, fado.WithID(large)); err != nil {
		return err
	}
	world.tell = func(string, ...any) {}
	if err := drain(); err != nil {
		return err
	}
	fmt.Fprintln(w, "\nthe limit of an agent:")
	_, err = db.Transition(ctx, "Order", large, "confirm", nil, agent)
	fmt.Fprintf(w, "  agent-7 confirms %s, 9,600.00 EUR: %s\n", large, answer(err))
	_, err = db.Transition(ctx, "Order", large, "confirm", nil, ann)
	fmt.Fprintf(w, "  ann confirms it: %s\n", answer(err))
	_, err = db.Transition(ctx, "Order", large, "finish", nil, agent)
	fmt.Fprintf(w, "  agent-7 says it is made: %s\n", answer(err))
	return nil
}
