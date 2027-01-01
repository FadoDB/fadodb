package store

import (
	"context"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/webauthn/webauthntest"
)

// Signing in, beside a key checked (BenchmarkWhoIsCalling): ADR-0071
// says a session and a pass are checked as a key is, with one hash and
// one lookup, and ADR-0088 that a sign-in checks one signature, where a
// password took 60 ms of PBKDF2. None of the three has a budget of its
// own; they are published with the release.

// BenchmarkSessionCaller checks the session of one of twenty people
// signed in: the request of a person's browser, before its command.
func BenchmarkSessionCaller(b *testing.B) {
	ctx := context.Background()
	s := openUsers(b, filepath.Join(b.TempDir(), "bench.fado"), &still{now: time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)})
	var token string
	// Twenty, not a thousand as the keys are: a session is found in a map
	// whatever their number.
	for i := range 20 {
		id := "person-" + strconv.Itoa(i)
		if _, err := s.CreateUser(ctx, User{ID: id, Kind: ActorPerson, Groups: []string{"finance"}}, machine); err != nil {
			b.Fatal(err)
		}
		inv, err := s.CreateInvitation(ctx, id, machine)
		if err != nil {
			b.Fatal(err)
		}
		session := invited(b, s, inv.Token, webauthntest.New(webauthntest.ES256), id+"'s phone")
		if i == 10 {
			token = session.Token
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if p, _, err := s.SessionCaller(ctx, token); err != nil || p.ID != "person-10" {
			b.Fatal(p, err)
		}
	}
}

// BenchmarkPassCaller checks the pass of the agent Ann connected,
// Claude, at the door for agents: the request of Claude at /mcp, before
// its tool.
func BenchmarkPassCaller(b *testing.B) {
	ctx := context.Background()
	s := openUsers(b, filepath.Join(b.TempDir(), "bench.fado"), &still{now: time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)})
	oauthPeople(b, s)
	passes := connect(b, s, claude, annUser, 0)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if p, err := s.PassCaller(ctx, passes.Pass, AddressAgents); err != nil || p.ID != "ann~claude.ai" {
			b.Fatal(p, err)
		}
	}
}

// BenchmarkPasskeyChecked is a person's passkey checked as they sign
// in, and their session made: what the page of signing in waits for.
// The device's own work, its signature, is not timed.
func BenchmarkPasskeyChecked(b *testing.B) {
	ctx := context.Background()
	s := openUsers(b, filepath.Join(b.TempDir(), "bench.fado"), &still{now: time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)})
	if _, err := s.CreateUser(ctx, User{ID: "ann", Kind: ActorPerson, Groups: []string{"finance"}}, machine); err != nil {
		b.Fatal(err)
	}
	inv, err := s.CreateInvitation(ctx, "ann", machine)
	if err != nil {
		b.Fatal(err)
	}
	phone := webauthntest.New(webauthntest.ES256)
	invited(b, s, inv.Token, phone, "Ann's phone")
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		b.StopTimer()
		question, err := s.SignInQuestion(acmeOrigin)
		if err != nil {
			b.Fatal(err)
		}
		answer, err := phone.Use(acmeOrigin, question)
		if err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		if sess, err := s.SignInWithPasskey(ctx, []byte(answer), acmeOrigin, officeAt, SessionLengths{}); err != nil || sess.User != "ann" {
			b.Fatal(sess, err)
		}
	}
}
