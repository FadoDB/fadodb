package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/model"
)

// The header a test makes is the one each form of proof checks.
func TestSignedHeader_EveryForm(t *testing.T) {
	body := []byte(bankMessage)
	now := time.Now()
	for _, p := range []model.Proof{
		{Form: model.ProofTimestampBody, Header: "bank-signature"},
		{Form: model.ProofBody, Header: "x-signature", Prefix: "sha256="},
		{Form: model.ProofBody, Header: "x-signature", Encoding: model.EncodingBase64},
		{Form: model.ProofShown, Header: "x-token", Prefix: "Bearer "},
	} {
		m := &Message{Headers: map[string]string{p.Header: signedHeader(p, bankSecret, body, now)}, Body: body}
		if !proven(p, bankSecret, m, now) {
			t.Errorf("%s %s: the header made does not prove the message", p.Form, p.Encoding)
		}
		if proven(p, "another secret", m, now) {
			t.Errorf("%s %s: the header proves it with any secret", p.Form, p.Encoding)
		}
	}
}

// test_inlet sends a real message through the real way and answers each
// step (ADR-0126, items 4 and 5).
func TestTestInlet(t *testing.T) {
	ctx := context.Background()
	var s *Store
	sent := 0
	// The server's own address: the message goes to the door, which hands
	// it to the database and keeps what became of it.
	self := func(ctx context.Context, path string, headers map[string]string, body []byte) (int, []byte, error) {
		sent++
		name := strings.TrimPrefix(path, InletAddress)
		receipt, err := s.Receive(ctx, name, &Message{Headers: headers, Body: body})
		m := InletMessage{At: time.Now().UnixMilli(), Inlet: name, Status: MessageRefused}
		switch {
		case errors.Is(err, ErrNotProven):
			m.Code = "unauthenticated"
			s.NoteInletMessage(m)
			return 401, []byte(`{"error":{"code":"unauthenticated"}}`), nil
		case err != nil:
			var e *Error
			errors.As(err, &e)
			m.Code = e.Code
			s.NoteInletMessage(m)
			return 409, []byte(fmt.Sprintf(`{"error":{"code":%q}}`, e.Code)), nil
		case receipt.Ignored:
			m.Status = MessageIgnored
			s.NoteInletMessage(m)
			return 200, []byte(`{"ok":true,"ignored":true}`), nil
		}
		m.Status, m.Document = MessageTaken, receipt.Document.Class+"/"+receipt.Document.ID
		s.NoteInletMessage(m)
		return 200, []byte(`{"ok":true}`), nil
	}
	// The server's own mail: the mail service sends the email on to the
	// inlet, as MailerSend does.
	var mailed []string
	sendMail := func(_ context.Context, to, subject, text string) error {
		mailed = append(mailed, to+"|"+subject)
		s.NoteInletMessage(InletMessage{At: time.Now().UnixMilli(), Inlet: "bank.paid", Status: MessageIgnored})
		return nil
	}
	s = bankDatabase(t, Options{Inbound: true, Secrets: secretsOfTheBank, SendToSelf: self, SendTestMail: sendMail, InletMailDomains: []string{"in.acme.example"}})
	if _, err := s.DefineInlet(ctx, []byte(bankPaid), olgaBoth); err != nil {
		t.Fatal(err)
	}
	steps := func(x *InletTest) string {
		var out []string
		for _, st := range x.Steps {
			out = append(out, strings.TrimSpace(fmt.Sprintf("%s %d %s %s", st.Step, st.Status, st.Code, st.Document)))
		}
		return strings.Join(out, ", ")
	}

	// The bank's payment, signed with the bank's secret: taken, and the
	// invoice it pays is real.
	got, err := s.TestInlet(ctx, "bank.paid", &Message{Body: []byte(bankMessage)}, "", olgaBoth)
	if err != nil {
		t.Fatal(err)
	}
	if got.By != TestByMessage || !got.Taken || steps(got) != "sent 200, taken 0, document 0  Invoice/FV/2026/11/0043" {
		t.Errorf("the test: %+v, %s", got, steps(got))
	}
	if doc, err := s.Get(ctx, "Invoice", "FV/2026/11/0043", annFin); err != nil || doc.State != "paid" {
		t.Errorf("the invoice after the test: %v, %v", doc, err)
	}
	// Sent again, the same payment is refused by the database: the step
	// says so with its code.
	if got, _ := s.TestInlet(ctx, "bank.paid", &Message{Body: []byte(strings.Replace(bankMessage, "ntc_8841", "ntc_8842", 1))}, "", olgaBoth); got.Taken || steps(got) != "sent 409, refused 409 wrong_state" {
		t.Errorf("a payment of a paid invoice: %+v, %s", got, steps(got))
	}
	// A message the inlet does not act on, with no body given.
	if got, _ := s.TestInlet(ctx, "bank.paid", nil, "", olgaBoth); got.Taken || steps(got) != "sent 200, ignored 0" {
		t.Errorf("an empty test: %s", steps(got))
	}

	// By email: to an address under a domain of the inlets only.
	if got, err := s.TestInlet(ctx, "bank.paid", nil, "test@novi.in.acme.example", olgaBoth); err != nil || got.By != TestByMail || steps(got) != "sent 0, ignored 0" ||
		len(mailed) != 1 || mailed[0] != "test@novi.in.acme.example|A test of bank.paid from Fado" {
		t.Errorf("a test by email: %+v, %v, %v", got, err, mailed)
	}

	for name, tc := range map[string]struct {
		inlet, to string
		by        Option
		want      string
	}{
		"a designer":                   {"bank.paid", "", As(Principal{ID: "dan", Kind: ActorPerson, System: []string{GroupDesigners}}), CodeForbidden},
		"no such inlet":                {"bank.stolen", "", olgaBoth, CodeUnknownInlet},
		"an address of another domain": {"bank.paid", "anybody@gmail.com", olgaBoth, CodeNotAllowed},
		"a domain that only ends so":   {"bank.paid", "x@evilin.acme.example", olgaBoth, CodeNotAllowed},
		"two addresses":                {"bank.paid", "a@in.acme.example, b@in.acme.example", olgaBoth, CodeBadValue},
	} {
		_, err := s.TestInlet(ctx, tc.inlet, nil, tc.to, tc.by)
		var e *Error
		if !errors.As(err, &e) || e.Code != tc.want {
			t.Errorf("%s: want %s, got %v", name, tc.want, err)
		}
	}
	if len(mailed) != 1 {
		t.Errorf("a refused test sent mail: %v", mailed)
	}

	// A server that knows no address of its own, sends no mail, or has no
	// secret refuses the test, and sends nothing.
	before := sent
	plain := bankDatabase(t, Options{Inbound: true, Secrets: secretsOfTheBank})
	if _, err := plain.DefineInlet(ctx, []byte(bankPaid), olgaBoth); err != nil {
		t.Fatal(err)
	}
	for _, to := range []string{"", "test@in.acme.example"} {
		var e *Error
		if _, err := plain.TestInlet(ctx, "bank.paid", nil, to, olgaBoth); !errors.As(err, &e) || e.Code != CodeNotSupported {
			t.Errorf("a server without the way (%q): %v", to, err)
		}
	}
	none := func(context.Context, string, string) (string, error) { return "", errors.New("no secret") }
	secretless := bankDatabase(t, Options{Inbound: true, Secrets: none, SendToSelf: self})
	if _, err := secretless.DefineInlet(ctx, []byte(bankPaid), olgaBoth); err != nil {
		t.Fatal(err)
	}
	var e *Error
	if _, err := secretless.TestInlet(ctx, "bank.paid", nil, "", olgaBoth); !errors.As(err, &e) || e.Code != CodeSecretUnavailable {
		t.Errorf("a test whose secret is not there: %v", err)
	}
	if sent != before {
		t.Errorf("a refused test sent %d messages", sent-before)
	}
}
