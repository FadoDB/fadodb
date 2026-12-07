package notify

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/FadoDB/fadodb/fado"
)

// A Mailer sends one mail to one person: MailerSend or SMTP of this
// package, or one of the program's own. Its error says what became of
// the mail: one that wraps ErrLater when asking again may help, a
// *Refused when the mail is refused for this person alone, and any
// other error when the mailer itself cannot send, for anybody: a key
// that is not taken, a sender the service does not know.
type Mailer interface {
	Send(ctx context.Context, m *Letter) error
}

// A Letter is one mail to one person, in plain text.
type Letter struct {
	// To is the person's address, and ToName their name, "" when the
	// record has none.
	To, ToName string
	// Subject is one line. Text is the body: what the rule said, for
	// whom the person is told when they act for somebody, and the
	// document's link.
	Subject, Text string
}

// ErrLater says the mail was not taken and asking again may help: the
// service did not answer, or asks to wait.
var ErrLater = errors.New("the mail was not taken, and asking again may help")

// Refused is the refusal of a mail for one person: an address the
// service does not take. Why is said among the missed.
type Refused struct{ Why string }

func (r *Refused) Error() string { return r.Why }

// Sender is who the mails are from: an address, and the name shown
// beside it.
type Sender struct{ Name, Email string }

// ParseSender reads a sender as a mail program writes one: an address,
// or a name and the address in angle brackets.
func ParseSender(written string) (Sender, error) {
	a, err := mail.ParseAddress(strings.TrimSpace(written))
	if err != nil || a.Address == "" {
		return Sender{}, errors.New(`it is no address of mail; write one as "fado@acme.example" or "FadoDB at Acme <fado@acme.example>"`)
	}
	return Sender{Name: a.Name, Email: a.Address}, nil
}

// maxSubject is the longest subject sent. A line of a mail holds 998
// bytes, and a subject is read at a glance.
const maxSubject = 250

// line makes one line of a text that a document's values wrote: a
// header of a mail takes no line break, and a value of a document may
// hold one.
func line(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// mails is the channel of the mail.
type mails struct{ n *Notifier }

func (c mails) has(r *fado.Reach) bool { return r.User.Email != "" }

// send writes the mail of one person and hands it to the mailer.
func (c mails) send(ctx context.Context, _ *fado.DB, r *fado.Reach, m message) ([]string, error) {
	// The body, for whom, and the link, each a paragraph (item 5: the
	// link is a line under the body).
	var parts []string
	for _, p := range []string{strings.TrimSpace(m.text), m.also, m.link} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	to := r.User.Email
	if a, err := mail.ParseAddress(to); err != nil || a.Address != to {
		return nil, errors.New("the address does not read as one of mail")
	}
	err := c.n.opts.Mail.Send(ctx, &Letter{To: to, ToName: line(r.User.Name), Subject: cut(line(m.title), maxSubject), Text: strings.Join(parts, "\n\n")})
	var refused *Refused
	switch {
	case err == nil:
		return nil, nil
	case errors.Is(err, ErrLater):
		return nil, errLater
	case errors.As(err, &refused):
		return nil, errors.New(refused.Why)
	}
	return nil, &broken{err}
}

// broken is the failure of a channel as a whole: nobody is sent
// anything until the server is put right, so the action fails and is
// tried again, and nobody is named as missed.
type broken struct{ err error }

func (b *broken) Error() string { return b.err.Error() }

/* ---------- MailerSend ---------- */

// MailerSendHost is the host of the sending service MailerSend, as an
// entry of package fado/outbound: a program lets the requests of the
// sender it gives MailerSend go there.
const MailerSendHost = "api.mailersend.com"

// MailerSend sends through the sending service MailerSend, with the key
// of an account whose domain the sender's address is of. out is the
// sender of package fado/outbound, made for MailerSendHost; key answers
// the key at each mail, so that a new one is taken without a restart.
func MailerSend(out fado.Outbound, key func(context.Context) (string, error), from Sender) Mailer {
	return &mailerSend{out: out, key: key, from: from, url: "https://" + MailerSendHost + "/v1/email"}
}

type mailerSend struct {
	out  fado.Outbound
	key  func(context.Context) (string, error)
	from Sender
	url  string
}

// noAngles is a name as MailerSend takes one: without angle brackets.
func noAngles(s string) string {
	return strings.TrimSpace(strings.NewReplacer("<", " ", ">", " ").Replace(s))
}

func (s *mailerSend) Send(ctx context.Context, m *Letter) error {
	key, err := s.key(ctx)
	if err != nil {
		return fmt.Errorf("Send mail reads the key of MailerSend, and %v", err)
	}
	type party struct {
		Email string `json:"email"`
		Name  string `json:"name,omitempty"`
	}
	body, err := json.Marshal(map[string]any{
		"from":    party{Email: s.from.Email, Name: noAngles(s.from.Name)},
		"to":      []party{{Email: m.To, Name: noAngles(m.ToName)}},
		"subject": m.Subject,
		"text":    m.Text,
	})
	if err != nil {
		return err
	}
	reply, err := s.out.Send(ctx, &fado.OutboundRequest{Method: "POST", URL: s.url, Body: body, Headers: []fado.Header{
		{Name: "Authorization", Value: "Bearer " + key},
		{Name: "Content-Type", Value: "application/json"},
		{Name: "Accept", Value: "application/json"},
	}})
	if err != nil {
		var refused *fado.Error
		if errors.As(err, &refused) {
			return errors.New("MailerSend may not be called: the sender of the program is not made for " + MailerSendHost)
		}
		return fmt.Errorf("%w: MailerSend gave no answer", ErrLater)
	}
	// What MailerSend says beside the status: warnings with a mail it
	// took, and the fields it refuses.
	var said struct {
		Message  string `json:"message"`
		Warnings []struct {
			Type       string `json:"type"`
			Recipients []struct {
				Reasons []string `json:"reasons"`
			} `json:"recipients"`
		} `json:"warnings"`
		Errors map[string][]string `json:"errors"`
	}
	_ = json.Unmarshal(reply.Body, &said)
	switch {
	case reply.Status >= 200 && reply.Status < 300:
		for _, w := range said.Warnings {
			if w.Type != "ALL_SUPPRESSED" {
				continue
			}
			// The service keeps a list of addresses it sends nothing to:
			// one that bounced, or whose owner complained.
			why := "MailerSend sends nothing to this address"
			if len(w.Recipients) > 0 && len(w.Recipients[0].Reasons) > 0 {
				why += ": " + strings.Join(w.Recipients[0].Reasons, ", ")
			}
			return &Refused{Why: why}
		}
		return nil
	case reply.Status == 408 || reply.Status == 429 || reply.Status >= 500:
		return fmt.Errorf("%w: MailerSend answered %d", ErrLater, reply.Status)
	case reply.Status == 401 || reply.Status == 403:
		return fmt.Errorf("MailerSend does not take the key of this server (%d)", reply.Status)
	case reply.Status == 422:
		// Refused for the address alone, the mail is this person's miss.
		// Anything else is the account's or the sender's: nobody gets a
		// mail until it is put right.
		fields := make([]string, 0, len(said.Errors))
		for f := range said.Errors {
			fields = append(fields, f)
		}
		sort.Strings(fields)
		var words []string
		person := len(fields) > 0
		for _, f := range fields {
			for _, w := range said.Errors[f] {
				words = append(words, w)
				// A limit of the account is said under "to" as well.
				for _, code := range []string{"#MS42204", "#MS42205", "#MS42225", "#MS42242"} {
					if strings.Contains(w, code) {
						person = false
					}
				}
			}
			if f != "to" && !strings.HasPrefix(f, "to.") {
				person = false
			}
		}
		why := said.Message
		if len(words) > 0 {
			why = strings.Join(words, " ")
		}
		if person {
			return &Refused{Why: "MailerSend refused the address: " + cut(line(why), 300)}
		}
		return errors.New("MailerSend refused the mail: " + cut(line(why), 300))
	}
	return fmt.Errorf("MailerSend refused the mail with %d", reply.Status)
}

/* ---------- a mail server of the client's own ---------- */

// SMTPOptions say how a mail server of the client's own is reached.
type SMTPOptions struct {
	// Addr is the server and its port, as "smtp.acme.example:587". On
	// port 465 the connection is encrypted from its first byte. On any
	// other port it is encrypted with STARTTLS before anything is said,
	// and a server that does not offer it is not used, unless it is on
	// this machine.
	Addr string
	// User signs in, with the password Password answers at each mail;
	// "" and the server is not signed in to.
	User     string
	Password func(context.Context) (string, error)
	// From is who the mails are from.
	From Sender
	// Timeout is how long one mail may take; half a minute when zero.
	Timeout time.Duration
	// Now is the clock; time.Now when nil.
	Now func() time.Time

	// tls is how the server's certificate is checked, for a test; by
	// the authorities the machine trusts when nil.
	tls *tls.Config
}

// SMTP sends through a mail server of the client's own.
func SMTP(o SMTPOptions) Mailer {
	if o.Timeout <= 0 {
		o.Timeout = 30 * time.Second
	}
	_, port, _ := net.SplitHostPort(o.Addr)
	return &smtpMailer{o: o, implicit: port == "465", local: onThisMachine}
}

type smtpMailer struct {
	o SMTPOptions
	// implicit says the connection is encrypted from its first byte:
	// port 465.
	implicit bool
	// local reports whether a host is this machine, to which alone a
	// mail goes in the open.
	local func(host string) bool
}

// onThisMachine reports whether a host is this machine.
func onThisMachine(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// loginAuth signs in the way LOGIN asks, which some mail servers offer
// in place of PLAIN.
type loginAuth struct{ user, password string }

func (a *loginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS && !onThisMachine(server.Name) {
		return "", nil, errors.New("the connection is not encrypted")
	}
	return "LOGIN", nil, nil
}

func (a *loginAuth) Next(fromServer []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	switch strings.ToLower(strings.TrimRight(strings.TrimSpace(string(fromServer)), ":")) {
	case "username":
		return []byte(a.user), nil
	case "password":
		return []byte(a.password), nil
	}
	return nil, errors.New("the mail server asks for what LOGIN does not hold")
}

// smtpError sorts what a mail server answered: 4xx is to be asked
// again, 5xx is a refusal.
func smtpError(err error) (code int, said string) {
	var p *textproto.Error
	if errors.As(err, &p) {
		return p.Code, line(p.Msg)
	}
	return 0, ""
}

func (s *smtpMailer) Send(ctx context.Context, m *Letter) error {
	o := s.o
	host, _, err := net.SplitHostPort(o.Addr)
	if err != nil {
		return fmt.Errorf("the mail server %q is no host and port", o.Addr)
	}
	password := ""
	if o.User != "" {
		if o.Password == nil {
			return errors.New("Send mail signs in to the mail server, and the program gave it no password")
		}
		if password, err = o.Password(ctx); err != nil {
			return fmt.Errorf("Send mail reads the password of the mail server, and %v", err)
		}
	}
	later := func(what string, err error) error {
		return fmt.Errorf("%w: the mail server %s %s (%v)", ErrLater, host, what, err)
	}
	// step sorts the server's answer to one step: asked again at 4xx
	// and when the line broke, a failure of the mailer at 5xx.
	step := func(what string, err error) error {
		if code, said := smtpError(err); code >= 500 {
			return fmt.Errorf("the mail server %s refused %s: %d %s", host, what, code, said)
		}
		return later("did not take "+what, err)
	}
	ctx, done := context.WithTimeout(ctx, o.Timeout)
	defer done()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", o.Addr)
	if err != nil {
		return later("is not reached", err)
	}
	defer conn.Close()
	if at, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(at)
	}
	config := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if o.tls != nil {
		config = o.tls.Clone()
		config.ServerName = host
	}
	encrypted := false
	if s.implicit {
		secure := tls.Client(conn, config)
		if err := secure.HandshakeContext(ctx); err != nil {
			var cert *tls.CertificateVerificationError
			if errors.As(err, &cert) {
				return fmt.Errorf("the mail server %s shows a certificate this machine does not trust: %v", host, cert.Err)
			}
			return later("did not start an encrypted connection", err)
		}
		conn, encrypted = secure, true
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return later("did not greet", err)
	}
	defer c.Close()
	name, err := os.Hostname()
	if err != nil || name == "" || strings.ContainsAny(name, " \t\r\n") {
		name = "localhost"
	}
	if err := c.Hello(name); err != nil {
		return step("the greeting", err)
	}
	if !encrypted {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(config); err != nil {
				var cert *tls.CertificateVerificationError
				if errors.As(err, &cert) {
					return fmt.Errorf("the mail server %s shows a certificate this machine does not trust: %v", host, cert.Err)
				}
				return step("an encrypted connection", err)
			}
			encrypted = true
		} else if !s.local(host) {
			return fmt.Errorf("the mail server %s offers no encrypted connection (STARTTLS), and mail is not sent in the open to another machine", host)
		}
	}
	if o.User != "" {
		ok, offered := c.Extension("AUTH")
		if !ok {
			return fmt.Errorf("the mail server %s takes no sign-in, and the settings give a user", host)
		}
		var auth smtp.Auth
		ways := strings.Fields(strings.ToUpper(offered))
		has := func(way string) bool {
			for _, w := range ways {
				if w == way {
					return true
				}
			}
			return false
		}
		switch {
		case has("PLAIN"):
			auth = smtp.PlainAuth("", o.User, password, host)
		case has("LOGIN"):
			auth = &loginAuth{user: o.User, password: password}
		default:
			return fmt.Errorf("the mail server %s signs people in by %s, and Send mail by PLAIN or LOGIN", host, strings.Join(ways, ", "))
		}
		if err := c.Auth(auth); err != nil {
			if code, _ := smtpError(err); code >= 500 {
				return fmt.Errorf("the mail server %s does not take the user and the password of this server (%d)", host, code)
			}
			return step("the sign-in", err)
		}
	}
	if err := c.Mail(o.From.Email); err != nil {
		return step("the sender "+o.From.Email, err)
	}
	if err := c.Rcpt(m.To); err != nil {
		if code, said := smtpError(err); code >= 500 {
			// The server knows no such person, or sends them nothing.
			return &Refused{Why: fmt.Sprintf("the mail server refused the address: %d %s", code, cut(said, 200))}
		}
		return later("did not take the address", err)
	}
	w, err := c.Data()
	if err != nil {
		return step("the mail", err)
	}
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	if _, err := w.Write(written(o.From, m, now())); err != nil {
		return later("did not take the mail", err)
	}
	if err := w.Close(); err != nil {
		return step("the mail", err)
	}
	// The mail is the server's from here; how it says goodbye changes
	// nothing.
	_ = c.Quit()
	return nil
}

// written is a mail as it goes over the wire: its headers, and the text
// in UTF-8.
func written(from Sender, m *Letter, at time.Time) []byte {
	var b bytes.Buffer
	header := func(name, value string) { b.WriteString(name + ": " + value + "\r\n") }
	header("From", (&mail.Address{Name: line(from.Name), Address: from.Email}).String())
	header("To", (&mail.Address{Name: line(m.ToName), Address: m.To}).String())
	header("Subject", mime.QEncoding.Encode("utf-8", line(m.Subject)))
	header("Date", at.Format(time.RFC1123Z))
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	domain := from.Email[strings.LastIndex(from.Email, "@")+1:]
	header("Message-ID", "<"+hex.EncodeToString(id)+"@"+domain+">")
	header("MIME-Version", "1.0")
	header("Content-Type", "text/plain; charset=utf-8")
	header("Content-Transfer-Encoding", "quoted-printable")
	// A program wrote it: an answering machine does not answer it.
	header("Auto-Submitted", "auto-generated")
	b.WriteString("\r\n")
	q := quotedprintable.NewWriter(&b)
	text := strings.ReplaceAll(strings.ReplaceAll(m.Text, "\r\n", "\n"), "\r", "\n")
	_, _ = q.Write([]byte(strings.ReplaceAll(text, "\n", "\r\n") + "\r\n"))
	_ = q.Close()
	return b.Bytes()
}
