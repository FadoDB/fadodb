package notify

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"net/textproto"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/fado"
	"github.com/FadoDB/fadodb/fado/outbound"
)

// kind names what a Mailer answered, as the channel sorts it.
func kind(err error) string {
	var refused *Refused
	switch {
	case err == nil:
		return "sent"
	case errors.Is(err, ErrLater):
		return "later"
	case errors.As(err, &refused):
		return "refused: " + refused.Why
	}
	return "broken: " + err.Error()
}

/* ---------- MailerSend ---------- */

// The replies are the ones MailerSend's documentation of POST /v1/email
// prints (developers.mailersend.com, read 2026-12-07).
func TestMailerSend(t *testing.T) {
	ctx := context.Background()
	type asked struct {
		auth, kind string
		body       map[string]any
	}
	var mu sync.Mutex
	var got []asked
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		got = append(got, asked{auth: r.Header.Get("Authorization"), kind: r.Header.Get("Content-Type"), body: body})
		mu.Unlock()
		if r.Method != "POST" || r.URL.Path != "/v1/email" {
			w.WriteHeader(404)
			return
		}
		to := body["to"].([]any)[0].(map[string]any)["email"].(string)
		answer := func(code int, text string) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			_, _ = io.WriteString(w, text)
		}
		switch {
		case r.Header.Get("Authorization") != "Bearer the-key":
			answer(401, `{"message":"Unauthenticated."}`)
		case body["from"].(map[string]any)["email"] != "fado@acme.example":
			answer(422, `{"message":"The given data was invalid.","errors":{"from.email":["The from.email domain must be verified in your account to send emails. #MS42207"]}}`)
		case to == "bounced@acme.example":
			answer(202, `{"message":"There are some warnings for your request.","warnings":[{"type":"ALL_SUPPRESSED","warning":"All of the recipients have been suppressed.","recipients":[{"email":"bounced@acme.example","name":"B","reasons":["hard_bounced"]}]}]}`)
		case to == "odd@acme.example":
			answer(422, `{"message":"The given data was invalid.","errors":{"to.0.email":["The to.0.email must be a valid email address. #MS42208"]}}`)
		case to == "limit@acme.example":
			answer(422, `{"message":"The given data was invalid.","errors":{"to":["You have reached your email usage limit. #MS42204"]}}`)
		case to == "busy@acme.example":
			w.Header().Set("Retry-After", "30")
			answer(429, `{"message":"Your account reached its rate limit of 120 requests/min. Please wait before trying again. #MS42903"}`)
		case to == "down@acme.example":
			answer(503, ``)
		default:
			w.Header().Set("X-Message-Id", "5e42957d51f1d94a1070a733")
			w.WriteHeader(202)
		}
	}))
	defer srv.Close()
	out, err := outbound.Allow(outbound.Options{Hosts: []string{srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	key := "the-key"
	var keyErr error
	make := func(from Sender) Mailer {
		m := MailerSend(out, func(context.Context) (string, error) { return key, keyErr }, from).(*mailerSend)
		m.url = srv.URL + "/v1/email"
		return m
	}
	from := Sender{Name: "FadoDB at <Acme>", Email: "fado@acme.example"}
	ms := make(from)
	letter := func(to string) *Letter {
		return &Letter{To: to, ToName: "Ann <Nowak>", Subject: "Expense of carol", Text: "a train ticket\n\nhttps://fado.acme.example/people.html#/Expense/1"}
	}

	// Taken: what was asked is what MailerSend's page says to ask.
	if got := kind(ms.Send(ctx, letter("ann@acme.example"))); got != "sent" {
		t.Fatalf("a mail MailerSend takes: %s", got)
	}
	want := map[string]any{
		"from":    map[string]any{"email": "fado@acme.example", "name": "FadoDB at  Acme"},
		"to":      []any{map[string]any{"email": "ann@acme.example", "name": "Ann  Nowak"}},
		"subject": "Expense of carol",
		"text":    "a train ticket\n\nhttps://fado.acme.example/people.html#/Expense/1",
	}
	if a := got[0]; a.auth != "Bearer the-key" || a.kind != "application/json" || fmt.Sprint(a.body) != fmt.Sprint(want) {
		t.Errorf("MailerSend was asked %+v, want the body %v", a, want)
	}

	for to, want := range map[string]string{
		// An address on MailerSend's list of those it sends nothing to,
		// and one it does not read: this person's miss.
		"bounced@acme.example": "refused: MailerSend sends nothing to this address: hard_bounced",
		"odd@acme.example":     "refused: MailerSend refused the address: The to.0.email must be a valid email address. #MS42208",
		// A limit of the account is nobody's miss: no mail goes out.
		"limit@acme.example": "broken: MailerSend refused the mail: You have reached your email usage limit. #MS42204",
		"busy@acme.example":  "later",
		"down@acme.example":  "later",
	} {
		if got := kind(ms.Send(ctx, letter(to))); got != want {
			t.Errorf("a mail to %s: %s, want %s", to, got, want)
		}
	}
	// A sender whose domain the account does not hold, and a key the
	// service does not take: the server's to put right.
	if got, want := kind(make(Sender{Email: "fado@elsewhere.example"}).Send(ctx, letter("ann@acme.example"))), "broken: MailerSend refused the mail: The from.email domain must be verified in your account to send emails. #MS42207"; got != want {
		t.Errorf("a sender MailerSend does not know: %s, want %s", got, want)
	}
	key = "another"
	if got, want := kind(ms.Send(ctx, letter("ann@acme.example"))), "broken: MailerSend does not take the key of this server (401)"; got != want {
		t.Errorf("a key MailerSend does not take: %s, want %s", got, want)
	}
	// No key: said in words that hold none.
	keyErr = errors.New("the server's secrets directory has no file mail/key")
	if got, want := kind(ms.Send(ctx, letter("ann@acme.example"))), "broken: Send mail reads the key of MailerSend, and the server's secrets directory has no file mail/key"; got != want {
		t.Errorf("no key: %s, want %s", got, want)
	}
	key, keyErr = "the-key", nil
	// The service does not answer.
	srv.Close()
	if got := kind(ms.Send(ctx, letter("ann@acme.example"))); got != "later" {
		t.Errorf("MailerSend gives no answer: %s, want later", got)
	}
	// A sender made for other hosts never reaches the service.
	other, _ := outbound.Allow(outbound.Options{Hosts: []string{"mail.acme.example"}})
	far := MailerSend(other, func(context.Context) (string, error) { return key, nil }, from)
	if got := kind(far.Send(ctx, letter("ann@acme.example"))); got != "broken: MailerSend may not be called: the sender of the program is not made for api.mailersend.com" {
		t.Errorf("a sender made for another host: %s", got)
	}
}

/* ---------- a mail server of the client's own ---------- */

// taken is a mail a server took.
type taken struct {
	from, to, user string
	secure         bool
	head           mail.Header
	text           string
}

// mailServer stands for a company's mail server: it speaks SMTP as one
// does, and keeps what it took.
type mailServer struct {
	t  *testing.T
	ln net.Listener
	// startTLS says it offers STARTTLS; implicit that it speaks TLS
	// from the first byte; ways how it signs people in.
	startTLS, implicit bool
	ways               string
	config             *tls.Config
	// refuse is what it answers to an address in place of taking it.
	refuse map[string]string

	mu  sync.Mutex
	got []taken
}

// certificate makes a certificate for 127.0.0.1 and the authorities
// that vouch for it: itself.
func certificate(t *testing.T) (*tls.Config, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "mail.acme.example"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}, pool
}

func newMailServer(t *testing.T, config *tls.Config, set func(*mailServer)) *mailServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &mailServer{t: t, ln: ln, config: config, refuse: map[string]string{}}
	set(s)
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(conn)
		}
	}()
	return s
}

func (s *mailServer) addr() string { return s.ln.Addr().String() }

func (s *mailServer) read() []taken {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.got
	s.got = nil
	return out
}

func (s *mailServer) serve(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	secure := false
	if s.implicit {
		c := tls.Server(conn, s.config)
		if c.Handshake() != nil {
			return
		}
		conn, secure = c, true
	}
	tp := textproto.NewConn(conn)
	say := func(format string, args ...any) { _ = tp.PrintfLine(format, args...) }
	say("220 mail.acme.example ESMTP")
	var one taken
	for {
		line, err := tp.ReadLine()
		if err != nil {
			return
		}
		verb, rest, _ := strings.Cut(line, " ")
		switch strings.ToUpper(verb) {
		case "EHLO", "HELO":
			lines := []string{"mail.acme.example"}
			if s.startTLS && !secure {
				lines = append(lines, "STARTTLS")
			}
			if s.ways != "" {
				lines = append(lines, "AUTH "+s.ways)
			}
			for i, l := range lines {
				if i < len(lines)-1 {
					say("250-%s", l)
				} else {
					say("250 %s", l)
				}
			}
		case "STARTTLS":
			say("220 Ready to start TLS")
			c := tls.Server(conn, s.config)
			if c.Handshake() != nil {
				return
			}
			conn, secure = c, true
			tp = textproto.NewConn(conn)
		case "AUTH":
			way, first, _ := strings.Cut(rest, " ")
			user, password := "", ""
			switch strings.ToUpper(way) {
			case "PLAIN":
				raw, _ := base64.StdEncoding.DecodeString(first)
				parts := strings.Split(string(raw), "\x00")
				if len(parts) == 3 {
					user, password = parts[1], parts[2]
				}
			case "LOGIN":
				say("334 %s", base64.StdEncoding.EncodeToString([]byte("Username:")))
				u, _ := tp.ReadLine()
				say("334 %s", base64.StdEncoding.EncodeToString([]byte("Password:")))
				p, _ := tp.ReadLine()
				ub, _ := base64.StdEncoding.DecodeString(u)
				pb, _ := base64.StdEncoding.DecodeString(p)
				user, password = string(ub), string(pb)
			}
			if user != "fado" || password != "the-password" {
				say("535 5.7.8 Authentication credentials invalid")
				continue
			}
			one.user = user
			say("235 2.7.0 Authentication successful")
		case "MAIL":
			one.from = strings.Trim(strings.TrimPrefix(strings.ToUpper(rest[:5]), "FROM:")+rest[5:], "<>")
			say("250 2.1.0 Ok")
		case "RCPT":
			to := strings.Trim(rest[3:], "<>")
			if answer := s.refuse[to]; answer != "" {
				say("%s", answer)
				continue
			}
			one.to = to
			say("250 2.1.5 Ok")
		case "DATA":
			say("354 End data with <CR><LF>.<CR><LF>")
			raw, err := io.ReadAll(tp.DotReader())
			if err != nil {
				return
			}
			m, err := mail.ReadMessage(strings.NewReader(string(raw)))
			if err != nil {
				say("554 5.6.0 The message does not read")
				continue
			}
			body, _ := io.ReadAll(quotedprintable.NewReader(m.Body))
			one.head, one.text, one.secure = m.Header, strings.ReplaceAll(string(body), "\r\n", "\n"), secure
			s.mu.Lock()
			s.got = append(s.got, one)
			s.mu.Unlock()
			one = taken{user: one.user}
			say("250 2.0.0 Ok: queued")
		case "QUIT":
			say("221 2.0.0 Bye")
			return
		default:
			say("502 5.5.2 Command not recognized")
		}
	}
}

func TestSMTP(t *testing.T) {
	ctx := context.Background()
	config, pool := certificate(t)
	trust := &tls.Config{RootCAs: pool}
	from := Sender{Name: "FadoDB at Acme", Email: "fado@acme.example"}
	password := func(context.Context) (string, error) { return "the-password", nil }
	at := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	letter := &Letter{To: "ann@acme.example", ToName: "Ann Nowak", Subject: "Wydatek: zażółć gęślą jaźń", Text: "Carol asks you to approve 120.00 PLN.\n.\nA line of one dot stands above; a long one follows: " + strings.Repeat("ż", 90) + "\n\nFor Jan Kowalski.\n\nhttps://fado.acme.example/people.html#/Expense/1"}

	// A server that offers STARTTLS and signs in by PLAIN, as most do.
	usual := newMailServer(t, config, func(s *mailServer) {
		s.startTLS, s.ways = true, "PLAIN LOGIN"
		s.refuse["nobody@acme.example"] = "550 5.1.1 No such user here"
		s.refuse["later@acme.example"] = "451 4.7.1 Try again later"
	})
	m := SMTP(SMTPOptions{Addr: usual.addr(), User: "fado", Password: password, From: from, Now: func() time.Time { return at }, tls: trust})
	if got := kind(m.Send(ctx, letter)); got != "sent" {
		t.Fatalf("a mail the server takes: %s", got)
	}
	got := usual.read()
	if len(got) != 1 {
		t.Fatalf("the server took %d mails, want 1", len(got))
	}
	one := got[0]
	subject, _ := new(mime.WordDecoder).DecodeHeader(one.head.Get("Subject"))
	fromHead, _ := mail.ParseAddress(one.head.Get("From"))
	toHead, _ := mail.ParseAddress(one.head.Get("To"))
	if !one.secure || one.user != "fado" || one.from != "fado@acme.example" || one.to != "ann@acme.example" {
		t.Errorf("the server took %+v: want it encrypted, signed in as fado, from fado@acme.example to ann@acme.example", one)
	}
	if subject != letter.Subject || fromHead == nil || fromHead.Name != "FadoDB at Acme" || fromHead.Address != "fado@acme.example" || toHead == nil || toHead.Name != "Ann Nowak" || toHead.Address != "ann@acme.example" {
		t.Errorf("the mail's head: subject %q, from %v, to %v", subject, fromHead, toHead)
	}
	if one.text != letter.Text+"\n" {
		t.Errorf("the mail's text is %q, want %q", one.text, letter.Text+"\n")
	}
	for name, want := range map[string]string{"Content-Type": "text/plain; charset=utf-8", "Content-Transfer-Encoding": "quoted-printable", "Auto-Submitted": "auto-generated", "Mime-Version": "1.0", "Date": "Wed, 09 Dec 2026 09:00:00 +0000"} {
		if got := one.head.Get(name); got != want {
			t.Errorf("the mail's %s is %q, want %q", name, got, want)
		}
	}
	if id := one.head.Get("Message-Id"); !strings.HasPrefix(id, "<") || !strings.HasSuffix(id, "@acme.example>") {
		t.Errorf("the mail's Message-ID is %q", id)
	}

	// What a document's value holds never becomes a header of the mail.
	if got := kind(m.Send(ctx, &Letter{To: "ann@acme.example", ToName: "Ann\r\nBcc: eve@elsewhere.example", Subject: "Expense\r\nBcc: eve@elsewhere.example", Text: "x"})); got != "sent" {
		t.Fatalf("a mail whose values hold line breaks: %s", got)
	}
	if got := usual.read(); len(got) != 1 || got[0].head.Get("Bcc") != "" || got[0].head.Get("Subject") != "Expense Bcc: eve@elsewhere.example" {
		t.Errorf("a line break in a value made a header: %+v", got)
	}

	// An address the server does not know is that person's miss; one it
	// cannot take now is asked again.
	if got, want := kind(m.Send(ctx, &Letter{To: "nobody@acme.example", Subject: "s", Text: "x"})), "refused: the mail server refused the address: 550 5.1.1 No such user here"; got != want {
		t.Errorf("an address the server does not know: %s, want %s", got, want)
	}
	if got := kind(m.Send(ctx, &Letter{To: "later@acme.example", Subject: "s", Text: "x"})); got != "later" {
		t.Errorf("an address the server cannot take now: %s, want later", got)
	}
	// A password the server does not take: the server's to put right,
	// said without the password.
	wrong := SMTP(SMTPOptions{Addr: usual.addr(), User: "fado", Password: func(context.Context) (string, error) { return "another", nil }, From: from, tls: trust})
	if got, want := kind(wrong.Send(ctx, letter)), "broken: the mail server 127.0.0.1 does not take the user and the password of this server (535)"; got != want {
		t.Errorf("a password the server does not take: %s, want %s", got, want)
	}
	// A certificate this machine does not trust: nothing is said to the
	// server, the password least of all.
	if got := kind(SMTP(SMTPOptions{Addr: usual.addr(), User: "fado", Password: password, From: from}).Send(ctx, letter)); !strings.HasPrefix(got, "broken: the mail server 127.0.0.1 shows a certificate this machine does not trust") {
		t.Errorf("a certificate nobody vouches for: %s", got)
	}
	if got := usual.read(); len(got) != 0 {
		t.Errorf("the server took %d mails it should not have", len(got))
	}

	// A server that signs in by LOGIN alone.
	login := newMailServer(t, config, func(s *mailServer) { s.startTLS, s.ways = true, "LOGIN" })
	if got := kind(SMTP(SMTPOptions{Addr: login.addr(), User: "fado", Password: password, From: from, tls: trust}).Send(ctx, letter)); got != "sent" {
		t.Errorf("a server that signs in by LOGIN: %s", got)
	}
	if got := login.read(); len(got) != 1 || got[0].user != "fado" || !got[0].secure {
		t.Errorf("the LOGIN server took %+v", got)
	}

	// A server that speaks TLS from the first byte, as on port 465.
	whole := newMailServer(t, config, func(s *mailServer) { s.implicit, s.ways = true, "PLAIN" })
	im := SMTP(SMTPOptions{Addr: whole.addr(), User: "fado", Password: password, From: from, tls: trust}).(*smtpMailer)
	im.implicit = true
	if got := kind(im.Send(ctx, letter)); got != "sent" {
		t.Errorf("a server on TLS from the first byte: %s", got)
	}
	if got := whole.read(); len(got) != 1 || !got[0].secure {
		t.Errorf("the TLS server took %+v", got)
	}

	// A server with no encryption: a relay on this machine is used in
	// the open, without signing in; on another machine it is not.
	open := newMailServer(t, config, func(s *mailServer) {})
	om := SMTP(SMTPOptions{Addr: open.addr(), From: from}).(*smtpMailer)
	if got := kind(om.Send(ctx, letter)); got != "sent" {
		t.Errorf("a relay on this machine: %s", got)
	}
	if got := open.read(); len(got) != 1 || got[0].secure || got[0].user != "" {
		t.Errorf("the relay took %+v", got)
	}
	om.local = func(string) bool { return false }
	if got, want := kind(om.Send(ctx, letter)), "broken: the mail server 127.0.0.1 offers no encrypted connection (STARTTLS), and mail is not sent in the open to another machine"; got != want {
		t.Errorf("a server on another machine with no encryption: %s, want %s", got, want)
	}
	if got := open.read(); len(got) != 0 {
		t.Errorf("a mail went in the open to another machine: %+v", got)
	}

	// Nobody answers at the address.
	gone, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := gone.Addr().String()
	gone.Close()
	if got := kind(SMTP(SMTPOptions{Addr: addr, From: from, Timeout: 2 * time.Second}).Send(ctx, letter)); got != "later" {
		t.Errorf("a server that is not there: %s, want later", got)
	}
}

// A rule's Send mail through the whole engine: who gets one, what it
// says, and what a mailer that cannot send does to the action.
func TestSendMail(t *testing.T) {
	ctx := context.Background()
	post := &postbox{}
	clock := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	tells := New(Options{Mail: post, Now: now})
	db, err := fado.Open(filepath.Join(t.TempDir(), "mail.fado"), fado.Options{Users: true, Actions: tells.Actions(), Now: now,
		Outbox: fado.OutboxOptions{Manual: true}, Links: fado.DocumentLinks{Document: "https://fado.acme.example/people.html#/{class}/{id}"}})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tells.Serve(db)
	if got := fmt.Sprint(tells.Channels()); got != "[mail]" {
		t.Fatalf("the notifier sends on %s, want mail alone", got)
	}
	olga := fado.As(fado.Principal{ID: "olga", Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators, fado.GroupDesigners}})
	as := func(id string) fado.Option { return fado.As(fado.Principal{ID: id, Kind: fado.ActorPerson}) }
	for _, u := range []fado.User{
		{ID: "olga", Kind: fado.ActorPerson, Name: "Olga Head", System: []string{fado.GroupAdministrators, fado.GroupDesigners}},
		{ID: "carol", Kind: fado.ActorPerson, Name: "Carol Field", Email: "carol@acme.example"},
		{ID: "ann", Kind: fado.ActorPerson, Name: "Ann Nowak", Groups: []string{"approvers"}, Email: "ann@acme.example"},
		{ID: "bob", Kind: fado.ActorPerson, Name: "Bob Reed", Groups: []string{"approvers"}, Email: "bob@acme.example"},
		{ID: "piotr", Kind: fado.ActorPerson, Groups: []string{"approvers"}},
	} {
		if _, err := db.CreateUser(ctx, u, olga); err != nil {
			t.Fatal(err)
		}
	}
	const class = `{
	  "name": "Expense", "title": "what",
	  "variables": {"what": {"type": "text", "required": true}, "sent": {"type": "number"}, "missed": {"type": "text"}},
	  "states": {"initial": "draft", "list": ["draft", "waiting", "noted"]},
	  "transitions": [{"name": "file", "from": "draft", "to": "waiting"}, {"name": "note", "from": "waiting", "to": "noted"}],
	  "rules": [
	    {"on": "enter", "state": "waiting",
	     "do": [{"action": "notify.mail",
	             "args": {"groups": ["\"approvers\""], "subject": "\"Expense: \" & what", "body": "CREATEDBY() & \" asks you to approve it.\""},
	             "into": {"sent": "sent", "missed": "missed"}}]},
	    {"on": "enter", "state": "noted",
	     "do": [{"action": "notify.mail", "args": {"users": ["CREATEDBY()"], "subject": "\"Noted: \" & what"}}]}
	  ],
	  "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE", "transition": {"file": "TRUE", "note": "TRUE"}}
	}`
	if _, err := db.DefineClass(ctx, []byte(class), olga); err != nil {
		t.Fatal(err)
	}
	// Bob acts for Ann.
	if _, err := db.Create(ctx, fado.SubstitutionClass, fado.Values{"by": "bob"}, as("ann")); err != nil {
		t.Fatal(err)
	}
	doc, err := db.Create(ctx, "Expense", fado.Values{"what": "a train\r\nticket"}, as("carol"))
	if err != nil {
		t.Fatal(err)
	}
	link := "https://fado.acme.example/people.html#/Expense/" + doc.ID

	// The key of the mail service is not taken: the action fails as a
	// whole, nobody is named as missed, and nothing is written back.
	post.answers(errors.New("MailerSend does not take the key of this server (401)"))
	if _, err := db.Transition(ctx, "Expense", doc.ID, "file", nil, as("carol")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Drain(ctx, olga); err != nil {
		t.Fatal(err)
	}
	rows, _ := db.Outbox(ctx, fado.OutboxFilter{}, olga)
	if len(rows) != 1 || rows[0].Status != "pending" || !strings.Contains(rows[0].ErrorMessage, "MailerSend does not take the key of this server (401)") {
		t.Fatalf("with a key the service does not take, the outbox holds %+v", rows)
	}
	if d, _ := db.Get(ctx, "Expense", doc.ID, olga); d.Values["missed"] != nil || d.Values["sent"] != nil {
		t.Errorf("a mailer that cannot send wrote back sent %v, missed %v", d.Values["sent"], d.Values["missed"])
	}

	// Put right, the action is tried again and everybody gets theirs:
	// the subject on one line, the body, for whom, and the link.
	post.answers(nil)
	clock = clock.Add(time.Hour)
	if _, err := db.Drain(ctx, olga); err != nil {
		t.Fatal(err)
	}
	want := "ann@acme.example (Ann Nowak): Expense: a train ticket | carol asks you to approve it. /  / " + link +
		" ;; bob@acme.example (Bob Reed): Expense: a train ticket | carol asks you to approve it. /  / Also for Ann Nowak. /  / " + link
	if got := post.read(); got != want {
		t.Errorf("the mails are\n %s\nwant\n %s", got, want)
	}
	d, _ := db.Get(ctx, "Expense", doc.ID, olga)
	if got, want := fmt.Sprint(d.Values["sent"], "|", d.Values["missed"]), "2|piotr: no address"; got != want {
		t.Errorf("Send mail reached %s, want %s", got, want)
	}

	// A mail with no body is its subject and the link. One person the
	// service refuses is that person's miss, and the action ran.
	post.answers(&Refused{Why: "MailerSend sends nothing to this address: hard_bounced"})
	if _, err := db.Transition(ctx, "Expense", doc.ID, "note", nil, as("carol")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Drain(ctx, olga); err != nil {
		t.Fatal(err)
	}
	if rows, _ := db.Outbox(ctx, fado.OutboxFilter{Status: "pending"}, olga); len(rows) != 0 {
		t.Errorf("after a refusal for one person, %d actions wait", len(rows))
	}
	second, _ := db.Create(ctx, "Expense", fado.Values{"what": "a taxi"}, as("carol"))
	post.answers(nil)
	for _, move := range []string{"file", "note"} {
		if _, err := db.Transition(ctx, "Expense", second.ID, move, nil, as("carol")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Drain(ctx, olga); err != nil {
		t.Fatal(err)
	}
	if got := post.read(); !strings.Contains(got, "carol@acme.example (Carol Field): Noted: a taxi | https://fado.acme.example/people.html#/Expense/"+second.ID) {
		t.Errorf("a mail with no body is %q", got)
	}
}
