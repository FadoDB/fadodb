package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

// The database keeps what became of every message its inlets were sent,
// one row each and never a body, for the days kept; an administrator reads
// them newest first with the counts by day (ADR-0126, item 3).
func TestInletMessages(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	o := Options{Inbound: true, Secrets: secretsOfTheBank, TimeZone: "Europe/Warsaw", InletKeepDays: 30,
		Now: func() time.Time { return now }}
	s := bankDatabase(t, o)
	if _, err := s.DefineInlet(ctx, []byte(bankPaid), olgaBoth); err != nil {
		t.Fatal(err)
	}
	ms := func(t time.Time) int64 { return t.UnixMilli() }
	// Two days, a message that came 40 days ago, and one for a name
	// that is no inlet.
	for _, m := range []InletMessage{
		{At: ms(now.Add(-26 * time.Hour)), Inlet: "BANK.PAID", Status: MessageTaken, Document: "Invoice/FV/2026/11/0043", TookMs: 3},
		{At: ms(now.Add(-25 * time.Hour)), Inlet: "bank.paid", Status: MessageRefused, Code: "unauthenticated"},
		{At: ms(now.Add(-2 * time.Hour)), Inlet: "bank.paid", Status: MessageIgnored},
		{At: ms(now.Add(-time.Hour)), Inlet: "bank.paid", Status: MessageRefused, Code: "wrong_state", TookMs: 1},
		{At: ms(now.Add(-40 * 24 * time.Hour)), Inlet: "bank.paid", Status: MessageTaken},
		{At: ms(now), Inlet: "bank.stolen", Status: MessageRefused, Code: "unknown_inlet"},
	} {
		s.NoteInletMessage(m)
	}
	got, err := s.InletMessages(ctx, "bank.paid", time.Time{}, "", 0, olgaBoth)
	if err != nil {
		t.Fatal(err)
	}
	// Newest first, under the inlet's own name; the old one is gone, and
	// the stranger's name was kept nowhere.
	var seen []string
	for _, m := range got.Messages {
		seen = append(seen, m.Inlet+" "+m.Status+" "+m.Code+" "+m.Document)
	}
	want := []string{"bank.paid refused wrong_state ", "bank.paid ignored  ", "bank.paid refused unauthenticated ", "bank.paid taken  Invoice/FV/2026/11/0043"}
	if len(seen) != len(want) {
		t.Fatalf("the messages: %q", seen)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Errorf("message %d: %q, want %q", i, seen[i], want[i])
		}
	}
	// The days are Warsaw's: 26 and 25 hours before ten on the 16th are
	// the 15th there.
	if len(got.Days) != 2 || got.Days[0] != (InletDay{Day: "2026-12-15", Taken: 1, Refused: 1}) || got.Days[1] != (InletDay{Day: "2026-12-16", Ignored: 1, Refused: 1}) {
		t.Errorf("the days: %+v", got.Days)
	}
	// The status narrows the messages and not the counts; the limit cuts.
	if refused, _ := s.InletMessages(ctx, "", time.Time{}, MessageRefused, 1, olgaBoth); len(refused.Messages) != 1 || refused.Messages[0].Code != "wrong_state" || len(refused.Days) != 2 {
		t.Errorf("the refused, one: %+v", refused)
	}
	// The message of 40 days ago is gone from the table, not only from
	// the period read.
	if long, _ := s.InletMessages(ctx, "bank.paid", now.Add(-60*24*time.Hour), "", 0, olgaBoth); len(long.Messages) != 4 {
		t.Errorf("since 60 days ago: %d messages", len(long.Messages))
	}
	// Since a moment.
	if since, _ := s.InletMessages(ctx, "", now.Add(-3*time.Hour), "", 0, olgaBoth); len(since.Messages) != 2 || len(since.Days) != 1 {
		t.Errorf("since three hours ago: %+v", since)
	}
	// Refused: another caller, a name that is no inlet, a status that is none.
	for name, tc := range map[string]struct {
		inlet, status string
		limit         int
		by            Option
		want          string
	}{
		"a member of finance":   {"bank.paid", "", 0, annFin, CodeForbidden},
		"no such inlet":         {"bank.stolen", "", 0, olgaBoth, CodeUnknownInlet},
		"a status that is none": {"bank.paid", "lost", 0, olgaBoth, CodeNotInValues},
		"a limit below one":     {"bank.paid", "", -1, olgaBoth, CodeOutOfRange},
	} {
		_, err := s.InletMessages(ctx, tc.inlet, time.Time{}, tc.status, tc.limit, tc.by)
		var e *Error
		if !errors.As(err, &e) || e.Code != tc.want {
			t.Errorf("%s: want %s, got %v", name, tc.want, err)
		}
	}

	// What waits is written when the store closes, and is there when it
	// opens again.
	s.NoteInletMessage(InletMessage{At: ms(now), Inlet: "bank.paid", Status: MessageTaken})
	path := s.path
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	o.Users, o.Outbox.Manual = true, true
	again, err := Open(path, o)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if after, err := again.InletMessages(ctx, "bank.paid", time.Time{}, MessageTaken, 0, olgaBoth); err != nil || len(after.Messages) != 2 {
		t.Errorf("after a reopening: %+v, %v", after, err)
	}
}

// A process that takes no messages keeps none.
func TestInletMessages_NotInbound(t *testing.T) {
	s := bankDatabase(t, Options{Secrets: secretsOfTheBank})
	s.NoteInletMessage(InletMessage{At: 1, Inlet: "bank.paid", Status: MessageTaken})
	got, err := s.InletMessages(context.Background(), "", time.Time{}, "", 0, olgaBoth)
	if err != nil || len(got.Messages) != 0 {
		t.Errorf("a process that takes no messages: %+v, %v", got, err)
	}
}
