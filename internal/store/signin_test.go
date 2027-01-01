package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/webauthn/webauthntest"
)

// A session (ADR-0071, item 5), from the passkey that begins it to its
// end: it is used, it ends unused, when its person is disabled and when
// an administrator ends it; a person lists their own; the log keeps
// every sign-in; and a session that holds is there when the database is
// opened again.
func TestSessions(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)
	clock := &still{now: now}
	path := filepath.Join(t.TempDir(), "acme.fado")
	s := openUsers(t, path, clock)
	for _, u := range []User{
		{ID: "olga", Kind: ActorPerson, System: []string{GroupAdministrators}},
		{ID: "ann", Kind: ActorPerson, Groups: []string{"finance"}},
		{ID: "ap-agent", Kind: ActorAgent, Groups: []string{"finance"}},
	} {
		if _, err := s.CreateUser(ctx, u, machine); err != nil {
			t.Fatal(err)
		}
	}

	// Olga is invited on the machine, and her passkey gives her the
	// session: nothing more is asked of an administrator.
	inv, err := s.CreateInvitation(ctx, "olga", machine)
	if err != nil {
		t.Fatal(err)
	}
	laptop := webauthntest.New(webauthntest.ES256)
	sess := invited(t, s, inv.Token, laptop, "Olga's laptop")
	if !strings.HasPrefix(sess.Token, sessionPrefix) || sess.Way != WayPasskey || sess.Ends != now.Add(30*24*time.Hour).Unix() {
		t.Fatalf("Olga's session: %+v", sess)
	}
	p, _, err := s.SessionCaller(ctx, sess.Token)
	if err != nil || p.ID != "olga" || len(p.System) != 1 {
		t.Fatalf("the caller of the session: %v %+v", err, p)
	}
	// A passkey that does not hold is refused in the same words as an
	// answer that is none.
	broken := *laptop
	broken.BreakSignature = true
	_, wrong := signIn(s, &broken, officeAt)
	_, none := s.SignInWithPasskey(ctx, []byte(`{"type":"public-key"}`), acmeOrigin, officeAt, SessionLengths{})
	if refusedWith(t, "a wrong signature", wrong, CodeSignInRefused).Message != refusedWith(t, "no passkey", none, CodeSignInRefused).Message {
		t.Errorf("the refusals differ: %v / %v", wrong, none)
	}

	// Ann's session holds while she uses it, ends after its time unused,
	// and ends when she is disabled.
	annInv, err := s.CreateInvitation(ctx, "ann", olga)
	if err != nil {
		t.Fatal(err)
	}
	phone := webauthntest.New(webauthntest.ES256)
	invited(t, s, annInv.Token, phone, "Ann's phone")
	question, _ := s.SignInQuestion(acmeOrigin)
	answer, _ := phone.Use(acmeOrigin, question)
	ann, err := s.SignInWithPasskey(ctx, []byte(answer), acmeOrigin, "10.0.0.8", SessionLengths{Idle: time.Hour})
	if err != nil || ann.Idle != 3600 || ann.User != "ann" {
		t.Fatalf("Ann's session: %v %+v", err, ann)
	}
	clock.set(clock.Now().Add(50 * time.Minute))
	if _, _, err := s.SessionCaller(ctx, ann.Token); err != nil {
		t.Errorf("Ann's session after 50 minutes: %v", err)
	}
	clock.set(clock.Now().Add(55 * time.Minute))
	if _, _, err := s.SessionCaller(ctx, ann.Token); err != nil {
		t.Errorf("Ann's session 55 minutes after she used it: %v", err)
	}
	clock.set(clock.Now().Add(61 * time.Minute))
	if _, _, err := s.SessionCaller(ctx, ann.Token); err != ErrUnknownKey {
		t.Errorf("Ann's session an hour unused: %v", err)
	}
	ann, err = signIn(s, phone, "10.0.0.8")
	if err != nil {
		t.Fatal(err)
	}
	// Her sessions: the one her invitation began, which holds its eight
	// hours, and this one.
	if list, err := s.Sessions(ctx, "", annUser); err != nil || len(list) != 2 || list[1].ID != ann.ID {
		t.Errorf("Ann's sessions: %v %+v", err, list)
	}
	if _, err := s.Sessions(ctx, "olga", annUser); err == nil {
		t.Error("Ann listed Olga's sessions")
	}
	disabled := true
	if _, err := s.SetUser(ctx, "ann", UserEdit{Disabled: &disabled}, olga); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SessionCaller(ctx, ann.Token); err != ErrUnknownKey {
		t.Errorf("the session of a disabled user: %v", err)
	}
	enabled := false
	s.SetUser(ctx, "ann", UserEdit{Disabled: &enabled}, olga)

	// Olga ends Ann's session; Ann ends none of Olga's.
	if err := s.EndSession(ctx, ann.ID, olga); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SessionCaller(ctx, ann.Token); err != ErrUnknownKey {
		t.Errorf("a session Olga ended: %v", err)
	}
	refusedWith(t, "a session that is another's", s.EndSession(ctx, sess.ID, annUser), CodeUnknownSession)

	// The log keeps every sign-in, refused ones too; it is an
	// administrator's.
	log, err := s.SignIns(ctx, SignInFilter{User: "olga"}, olga)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range log {
		mark := "ok"
		if !e.OK {
			mark = "refused"
		}
		got = append(got, e.Way+" "+mark)
	}
	if want := "passkey ok passkey refused"; strings.Join(got, " ") != want {
		t.Errorf("Olga's sign-ins:\n%s\nwant\n%s", strings.Join(got, " "), want)
	}
	if _, err := s.SignIns(ctx, SignInFilter{}, annUser); err == nil {
		t.Error("Ann read the log of sign-ins")
	}

	// Opened again, a session that holds is there, and one that was
	// ended is not.
	kept, err := signIn(s, phone, "10.0.0.8")
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = openUsers(t, path, clock)
	if p, _, err := s.SessionCaller(ctx, kept.Token); err != nil || p.ID != "ann" {
		t.Errorf("Ann's session after the database was opened again: %v %+v", err, p)
	}
	if _, _, err := s.SessionCaller(ctx, ann.Token); err != ErrUnknownKey {
		t.Errorf("an ended session after the database was opened again: %v", err)
	}
}

// Sign-ins that keep failing wait: five within a quarter of an hour for
// one person, and the wait grows.
func TestSignInsThatKeepFailingWait(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)
	clock := &still{now: now}
	s := openUsers(t, filepath.Join(t.TempDir(), "acme.fado"), clock)
	s.CreateUser(ctx, User{ID: "ann", Kind: ActorPerson}, machine)
	inv, _ := s.CreateInvitation(ctx, "ann", machine)
	phone := webauthntest.New(webauthntest.ES256)
	invited(t, s, inv.Token, phone, "Ann's phone")
	// A copy of her passkey that signs wrongly, as a guess at it would.
	guess := *phone
	guess.BreakSignature = true
	for i := 0; i < 5; i++ {
		_, err := signIn(s, &guess, "10.0.0.9")
		refusedWith(t, "a guess", err, CodeSignInRefused)
	}
	_, err := signIn(s, phone, "10.0.0.8")
	refusedWith(t, "the right passkey after five guesses", err, CodeTooManyAttempts)
	clock.set(now.Add(2 * time.Second))
	if _, err := signIn(s, phone, "10.0.0.8"); err != nil {
		t.Errorf("after the wait: %v", err)
	}
}

// The wait after the fifth failure is a second, though the clock turns a
// second between that failure and the next try: five guesses at the
// end of one second, and the right passkey two milliseconds later, at
// the start of the next, waits. A slow runner of the chapter's test met
// it.
func TestTheWaitHoldsAcrossTheTurnOfASecond(t *testing.T) {
	ctx := context.Background()
	end := time.Date(2026, 11, 25, 9, 0, 0, 999_000_000, time.UTC)
	clock := &still{now: end}
	s := openUsers(t, filepath.Join(t.TempDir(), "acme.fado"), clock)
	s.CreateUser(ctx, User{ID: "ann", Kind: ActorPerson}, machine)
	inv, _ := s.CreateInvitation(ctx, "ann", machine)
	phone := webauthntest.New(webauthntest.ES256)
	invited(t, s, inv.Token, phone, "Ann's phone")
	guess := *phone
	guess.BreakSignature = true
	for i := 0; i < 5; i++ {
		_, err := signIn(s, &guess, "10.0.0.9")
		refusedWith(t, "a guess", err, CodeSignInRefused)
	}
	clock.set(end.Add(2 * time.Millisecond))
	_, err := signIn(s, phone, "10.0.0.8")
	refusedWith(t, "the right passkey 2 ms after the fifth guess", err, CodeTooManyAttempts)
	clock.set(end.Add(1001 * time.Millisecond))
	if _, err := signIn(s, phone, "10.0.0.8"); err != nil {
		t.Errorf("a second after the fifth guess: %v", err)
	}
}

// A database made before passwords went (ADR-0088, item 11, step 4):
// its tables of passwords, of the links that set one and of the second
// steps stay as they are, and nothing reads or writes them. A person who
// has a passkey signs in. A person who has only a password has no way
// in, and the session their password began holds no more, until an
// administrator invites them. A new database has none of the three
// tables.
func TestADatabaseWithPasswordsInIt(t *testing.T) {
	// The test writes the three tables into the file as the engine before
	// did, so it is one of SQLite's own: on Postgres the store's tests
	// have no file to write them into.
	onSQLite(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	clock := &still{now: now}
	path := filepath.Join(t.TempDir(), "acme.fado")
	s := openUsers(t, path, clock)
	tables := func(path string) map[string]int {
		t.Helper()
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		out := map[string]int{}
		for _, name := range []string{"fado_passwords", "fado_password_links", "fado_second_steps"} {
			var made int
			if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?", name).Scan(&made); err != nil {
				t.Fatal(err)
			}
			if made == 0 {
				continue
			}
			var rows int
			if err := db.QueryRow("SELECT count(*) FROM " + name).Scan(&rows); err != nil {
				t.Fatal(err)
			}
			out[name] = rows
		}
		return out
	}
	// A new database makes none of the three.
	if have := tables(path); len(have) != 0 {
		t.Fatalf("a new database has %v", have)
	}
	for _, u := range []User{
		{ID: "olga", Kind: ActorPerson, System: []string{GroupAdministrators}},
		{ID: "ann", Kind: ActorPerson, Groups: []string{"finance"}},
		{ID: "jan", Kind: ActorPerson, Groups: []string{"finance"}},
	} {
		if _, err := s.CreateUser(ctx, u, machine); err != nil {
			t.Fatal(err)
		}
	}
	// Olga has a passkey.
	inv, _ := s.CreateInvitation(ctx, "olga", machine)
	laptop := webauthntest.New(webauthntest.ES256)
	olgas := invited(t, s, inv.Token, laptop, "Olga's laptop")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	// What the engine before left in the file, written as it wrote it:
	// the three tables, a password of Olga's and of Jan's, a second step
	// of Olga's, a link of Ann's that was never used, a session Jan's
	// password began, and their entries in the log of sign-ins.
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	at := now.Unix()
	for _, stmt := range []struct {
		text string
		args []any
	}{
		{`CREATE TABLE fado_passwords (user TEXT PRIMARY KEY, hash BLOB NOT NULL, salt BLOB NOT NULL, rounds INTEGER NOT NULL, set_at INTEGER NOT NULL, set_by TEXT NOT NULL)`, nil},
		{`CREATE TABLE fado_second_steps (user TEXT PRIMARY KEY, secret BLOB NOT NULL, codes TEXT NOT NULL, last_step INTEGER NOT NULL, set_at INTEGER NOT NULL)`, nil},
		{`CREATE TABLE fado_password_links (id TEXT PRIMARY KEY, user TEXT NOT NULL, hash BLOB NOT NULL, made_at INTEGER NOT NULL, made_by TEXT NOT NULL, ends INTEGER NOT NULL, used_at INTEGER NOT NULL)`, nil},
		{`INSERT INTO fado_passwords (user, hash, salt, rounds, set_at, set_by) VALUES ('olga', x'01', x'02', 600000, ?, 'olga'), ('jan', x'03', x'04', 600000, ?, 'jan')`, []any{at, at}},
		{`INSERT INTO fado_second_steps (user, secret, codes, last_step, set_at) VALUES ('olga', x'05', '[]', 0, ?)`, []any{at}},
		{`INSERT INTO fado_password_links (id, user, hash, made_at, made_by, ends, used_at) VALUES ('L1', 'ann', x'06', ?, 'olga', ?, 0)`, []any{at, at + 86400}},
		{`INSERT INTO fado_sessions (id, user, hash, way, address, created_at, used_at, ends, idle, ended_at, ended_by) VALUES ('JANSESSION', 'jan', ?, 'password', '10.0.0.9', ?, ?, ?, 28800, 0, '')`, nil},
	} {
		args := stmt.args
		if strings.Contains(stmt.text, "JANSESSION") {
			sum := hashSecret(strings.Repeat("A", secretLen))
			args = []any{sum[:], at, at, at + 30*86400}
		}
		if _, err := old.Exec(stmt.text, args...); err != nil {
			t.Fatalf("%s: %v", stmt.text[:40], err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	before := tables(path)
	if before["fado_passwords"] != 2 || before["fado_second_steps"] != 1 || before["fado_password_links"] != 1 {
		t.Fatalf("what the file holds before: %v", before)
	}

	// The engine of today opens it.
	s = openUsers(t, path, clock)
	// Olga's passkey signs her in, and the session it began holds: her
	// password and her second step are asked by nobody.
	if p, _, err := s.SessionCaller(ctx, olgas.Token); err != nil || p.ID != "olga" {
		t.Errorf("Olga's session, begun with her passkey: %v %+v", err, p)
	}
	if _, err := signIn(s, laptop, officeAt); err != nil {
		t.Errorf("Olga signs in with her passkey: %v", err)
	}
	// The session Jan's password began holds no more, and is not listed.
	jans := sessionPrefix + "JANSESSION"[:keyIDLen] + "_" + strings.Repeat("A", secretLen)
	if _, _, err := s.SessionCaller(ctx, jans); err != ErrUnknownKey {
		t.Errorf("the session a password began: %v", err)
	}
	if list, err := s.Sessions(ctx, "jan", olga); err != nil || len(list) != 0 {
		t.Errorf("Jan's sessions: %v %+v", err, list)
	}
	// Jan has a password and no passkey: he has no way in until an
	// administrator invites him, and then his passkey lets him in.
	if keys, err := s.Passkeys(ctx, "jan", olga); err != nil || len(keys) != 0 {
		t.Fatalf("Jan's passkeys: %v %+v", err, keys)
	}
	jan, err := s.CreateInvitation(ctx, "jan", olga)
	if err != nil {
		t.Fatal(err)
	}
	phone := webauthntest.New(webauthntest.ES256)
	if sess := invited(t, s, jan.Token, phone, "Jan's phone"); sess.User != "jan" || sess.Way != WayPasskey {
		t.Errorf("Jan's session with his invitation: %+v", sess)
	}
	if _, err := signIn(s, phone, officeAt); err != nil {
		t.Errorf("Jan signs in with his passkey: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	// The three tables hold what they held.
	if after := tables(path); after["fado_passwords"] != 2 || after["fado_second_steps"] != 1 || after["fado_password_links"] != 1 {
		t.Errorf("what the file holds after: %v, before %v", after, before)
	}
}
