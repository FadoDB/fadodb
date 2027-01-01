package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/webauthn/webauthntest"
)

// On Postgres the documents and the logs do not wait for each other
// (ADR-0139, item 4): a document is saved while the log's turn is
// another program's, and an entry while the documents' turn is.
func TestPostgres_DocumentsAndLogsWaitForThemselves(t *testing.T) {
	if testPath == nil {
		t.Skip("a test of the store on Postgres, run by postgres/storetests")
	}
	ctx := context.Background()
	s, path := openStore(t, Options{})
	defineInvoice(t, s)
	if s.log.to.conn != nil {
		t.Error("the log's writer has a connection before its first entry")
	}
	release := holdLog(t, s, path)
	defer release()
	read := make(chan error, 1)
	go func() { read <- s.logRead(ctx, options{principal: acmeMarek}, aStatement("SELECT 1")) }()
	waitForLog(t, s, 0)
	if _, err := s.Create(ctx, "Invoice", sampleValues(), As(alice)); err != nil {
		t.Errorf("a document while an entry waits: %v", err)
	}
	select {
	case err := <-read:
		t.Errorf("the entry did not wait for the other program's: %v", err)
	default:
	}
	release()
	if err := <-read; err != nil {
		t.Error(err)
	}

	other := behind(t, path)
	defer other.Close()
	theirs, err := other.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer theirs.Rollback()
	if _, err := theirs.Exec(`LOCK TABLE fado_writer IN EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	if err := s.logRead(ctx, options{principal: acmeMarek}, aStatement("SELECT 2")); err != nil {
		t.Errorf("an entry while another program writes documents: %v", err)
	}
}

// A change that writes an entry of its own takes the log's turn for it
// (ADR-0139, item 5): it waits for the log's writer, and when that takes
// too long neither the change nor the entry is there.
func TestPostgres_AChangeTakesTheLogsTurn(t *testing.T) {
	if testPath == nil {
		t.Skip("a test of the store on Postgres, run by postgres/storetests")
	}
	ctx := context.Background()
	at := &still{now: time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)}
	path := filepath.Join(t.TempDir(), "acme.fado")
	s := openUsers(t, path, at)
	if _, err := s.CreateUser(ctx, User{ID: "ann", Kind: ActorPerson}, machine); err != nil {
		t.Fatal(err)
	}
	inv, err := s.CreateInvitation(ctx, "ann", machine)
	if err != nil {
		t.Fatal(err)
	}
	// Ann adds her passkey with her invitation, which signs her in: the
	// session and the entry of the log are one change. Each try answers
	// a question of its own, since a question holds once.
	phone := webauthntest.New(webauthntest.ES256)
	enter := func() error {
		question, err := s.InvitationQuestion(ctx, inv.Token, acmeOrigin)
		if err != nil {
			return err
		}
		answer, err := phone.Make(acmeOrigin, question)
		if err != nil {
			return err
		}
		_, err = s.UseInvitation(ctx, inv.Token, []byte(answer), "Ann's phone", acmeOrigin, "10.0.0.7", SessionLengths{})
		return err
	}
	release := holdLog(t, s, path)
	defer release()
	defer func(was time.Duration) { writerWait = was }(writerWait)
	writerWait = 300 * time.Millisecond
	if err := enter(); code(err) != CodeStorage {
		t.Errorf("a sign-in while the log's turn is another program's: %v", err)
	}
	release()
	writerWait = 10 * time.Second
	if err := enter(); err != nil {
		t.Errorf("the same sign-in afterwards: %v", err)
	}
	if got, err := s.SignIns(ctx, SignInFilter{}, olga); err != nil || len(got) != 1 || !got[0].OK {
		t.Errorf("the log of sign-ins: %+v, %v", got, err)
	}
}

// The log's writer makes its connection again when it was lost: the
// entry it was lost under is told as missing at worst, and the next is
// saved, with the documents undisturbed.
func TestPostgres_TheLogsConnectionComesBack(t *testing.T) {
	if testPath == nil {
		t.Skip("a test of the store on Postgres, run by postgres/storetests")
	}
	ctx := context.Background()
	s, path := openStore(t, Options{})
	save := func(text string) error {
		return s.logRead(ctx, options{principal: acmeMarek}, aStatement(text))
	}
	if err := save("SELECT 1"); err != nil {
		t.Fatal(err)
	}
	var pid int
	if err := s.log.to.conn.QueryRowContext(ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
		t.Fatal(err)
	}
	other := behind(t, path)
	defer other.Close()
	if _, err := other.Exec("SELECT pg_terminate_backend($1)", pid); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var there bool
		if err := other.QueryRow("SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE pid = $1)", pid).Scan(&there); err != nil {
			t.Fatal(err)
		}
		if !there {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the connection is still there")
		}
	}
	if err := save("SELECT 2"); err != nil {
		t.Errorf("the entry after the connection was lost: %v", err)
	}
	if got := logOf(t, s, ReadsFilter{}); len(got) != 2 {
		t.Errorf("the log holds %+v", got)
	}
}

// Postgres takes no text with a zero byte and says so at the COMMIT, for
// all that travels with it: the statement that has one is refused, and
// the entries of the others are saved.
func TestPostgres_AnEntryPostgresDoesNotTake(t *testing.T) {
	if testPath == nil {
		t.Skip("a test of the store on Postgres, run by postgres/storetests")
	}
	ctx := context.Background()
	s, path := openStore(t, Options{})
	release := holdLog(t, s, path)
	defer release()
	texts := []string{"SELECT 1", "SELECT 'a\x00b'", "SELECT 2"}
	answers := make([]chan error, len(texts))
	for i, text := range texts {
		answers[i] = make(chan error, 1)
		go func() { answers[i] <- s.logRead(ctx, options{principal: acmeMarek}, aStatement(text)) }()
		waitForLog(t, s, i)
	}
	release()
	for i := range texts {
		if err := <-answers[i]; (err != nil) != (i == 1) {
			t.Errorf("%q: %v", texts[i], err)
		}
	}
	if got := logOf(t, s, ReadsFilter{}); len(got) != 2 {
		t.Errorf("the log holds %+v", got)
	}
}

// The log's writer waits for the disk when the documents' writer does.
func TestPostgres_HowSureAnEntryIs(t *testing.T) {
	if testPath == nil {
		t.Skip("a test of the store on Postgres, run by postgres/storetests")
	}
	ctx := context.Background()
	// The address of a test turns the wait for the disk off for every
	// connection; this one leaves it to the store.
	address := testPath
	testPath = func(path string) string { return strings.Replace(address(path), "synchronous_commit=off&", "", 1) }
	defer func() { testPath = address }()
	for _, how := range []string{"FULL", "NORMAL"} {
		s, _ := openStore(t, Options{Synchronous: how})
		if err := s.logRead(ctx, options{principal: acmeMarek}, aStatement("SELECT 1")); err != nil {
			t.Fatal(err)
		}
		var documents, logs string
		if err := s.writer.QueryRowContext(ctx, "SHOW synchronous_commit").Scan(&documents); err != nil {
			t.Fatal(err)
		}
		if err := s.log.to.conn.QueryRowContext(ctx, "SHOW synchronous_commit").Scan(&logs); err != nil {
			t.Fatal(err)
		}
		if documents != logs || (how == "NORMAL") != (logs == "off") {
			t.Errorf("%s: the documents' writer has synchronous_commit %s and the log's writer %s", how, documents, logs)
		}
	}
}
