package store

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/FadoDB/fadodb/internal/model"
)

// A test of an inlet sends a real message through the real way (ADR-0126,
// items 4 and 5): signed with the inlet's own secret, to the server's own
// public address, or, given an address, as an email through the server's
// own mail to a domain its inlets take mail at. The message passes all a
// sender's message passes, and its document is real and stays.

// testMailWait is how long a test by email waits for the email to come
// back as a message of the inlet.
const testMailWait = 25 * time.Second

// InletTestStep is one step of a test, with the milliseconds since the
// test began.
type InletTestStep struct {
	Step     string `json:"step"`
	Ms       int64  `json:"ms"`
	Status   int    `json:"status,omitempty"`
	Code     string `json:"code,omitempty"`
	Document string `json:"document,omitempty"`
}

// InletTest is the answer of test_inlet: how the message went, step by
// step, and whether the inlet took it.
type InletTest struct {
	Inlet string          `json:"inlet"`
	By    string          `json:"by"`
	Taken bool            `json:"taken"`
	Steps []InletTestStep `json:"steps"`
}

// The ways a test is sent.
const (
	TestByMessage = "message"
	TestByMail    = "mail"
)

// signedHeader is the header a sender of the inlet puts on a message: the
// one the proof reads, made with the secret as the proof checks it.
func signedHeader(p model.Proof, secret string, body []byte, now time.Time) string {
	switch p.Form {
	case model.ProofTimestampBody:
		ts := strconv.FormatInt(now.Unix(), 10)
		return "t=" + ts + ",v1=" + Sign(secret, ts, body)
	case model.ProofBody:
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		if p.Encoding == model.EncodingBase64 {
			return p.Prefix + base64.StdEncoding.EncodeToString(mac.Sum(nil))
		}
		return p.Prefix + hex.EncodeToString(mac.Sum(nil))
	}
	return p.Prefix + secret
}

// mailDomainTaken says whether an address is under a domain the server's
// settings list for its inlets: the domain itself or one of its
// subdomains.
func (s *Store) mailDomainTaken(address string) bool {
	at := strings.LastIndexByte(address, '@')
	if at < 0 {
		return false
	}
	domain := strings.ToLower(address[at+1:])
	for _, d := range s.mailDomains {
		d = strings.ToLower(strings.TrimPrefix(d, "."))
		if d != "" && (domain == d || strings.HasSuffix(domain, "."+d)) {
			return true
		}
	}
	return false
}

// TestInlet sends a real message to an inlet through the real way, for a
// database administrator (ADR-0126, items 4 and 5; the owner's ruling of
// 2026-12-17: one test). Without to, the message is signed with the
// inlet's own secret and sent to the server's own public address; with
// to, the server sends one email through its own mail to that address,
// which must be under a domain its settings list for its inlets, and
// waits for it to come back. The answer gives each step with its time.
func (s *Store) TestInlet(ctx context.Context, name string, m *Message, to string, opts ...Option) (*InletTest, error) {
	if _, e := s.keeper(ctx, opts, "test an inlet"); e != nil {
		return nil, e
	}
	in := s.inletNamed(name)
	if in == nil {
		e := errf(CodeUnknownInlet, "", "there is no inlet %q", name)
		e.Path = "/inlet"
		return nil, e
	}
	info := s.inletInfo(in)
	if !info.Available {
		return nil, hintf(CodeNotSupported, "", "this server does not act on the messages of "+strconv.Quote(info.Name)+": "+info.Why, "list_inlets says why")
	}
	// The door keeps a message at the moment of the machine's clock, so
	// the test is timed by it too.
	began := time.Now()
	ms := func() int64 { return time.Since(began).Milliseconds() }
	out := &InletTest{Inlet: info.Name, Steps: []InletTestStep{}}
	if to != "" {
		out.By = TestByMail
		if s.testMailFn == nil {
			return nil, hintf(CodeNotSupported, "", "this server sends no mail", "the settings' notify.mail gives it a way to send one")
		}
		if a, err := mail.ParseAddress(to); err != nil || a.Address != to {
			return nil, &Error{Code: CodeBadValue, Path: "/to", Message: strconv.Quote(to) + " is not one email address"}
		}
		if !s.mailDomainTaken(to) {
			e := hintf(CodeNotAllowed, "", "a test mail goes only to an address under a domain the server takes mail at for its inlets", "the settings' inbound.mail_domains lists them")
			e.Path = "/to"
			return nil, e
		}
		subject := "A test of " + info.Name + " from Fado"
		text := "This email was sent by a test of the inlet " + info.Name + ", at " + began.UTC().Format(time.RFC3339) + ".\n"
		if err := s.testMailFn(ctx, to, subject, text); err != nil {
			out.Steps = append(out.Steps, InletTestStep{Step: "sent", Ms: ms(), Code: CodeActionError})
			return out, nil
		}
		out.Steps = append(out.Steps, InletTestStep{Step: "sent", Ms: ms()})
		return s.awaitTest(ctx, out, began, ms, testMailWait)
	}

	out.By = TestByMessage
	if s.selfFn == nil {
		return nil, hintf(CodeNotSupported, "", "this server does not know its own public address", "the settings' url gives it")
	}
	secret, err := s.secretFn(ctx, in.spec.Connection, in.spec.Proof.Secret)
	if err != nil || secret == "" {
		e := errf(CodeSecretUnavailable, "", "the secret %s of %s is not there", in.spec.Proof.Secret, in.spec.Connection)
		e.Path = "/inlet"
		return nil, e
	}
	if m == nil {
		m = &Message{}
	}
	body := m.Body
	if len(body) == 0 {
		body = []byte(`{"test": true}`)
	}
	headers := map[string]string{}
	for k, v := range m.Headers {
		headers[k] = v
	}
	if _, typed := headers["Content-Type"]; !typed {
		headers["Content-Type"] = "application/json"
		if m.Form {
			headers["Content-Type"] = "application/x-www-form-urlencoded"
		}
	}
	headers[in.spec.Def.Proof.Header] = signedHeader(in.spec.Proof, secret, body, s.now())
	path := InletAddress + info.Name
	if len(m.Params) > 0 {
		q := make([]string, 0, len(m.Params))
		for k, v := range m.Params {
			q = append(q, url.QueryEscape(k)+"="+url.QueryEscape(v))
		}
		path += "?" + strings.Join(q, "&")
	}
	status, answer, err := s.selfFn(ctx, path, headers, body)
	if err != nil {
		out.Steps = append(out.Steps, InletTestStep{Step: "sent", Ms: ms(), Code: CodeActionError})
		return out, nil
	}
	out.Steps = append(out.Steps, InletTestStep{Step: "sent", Ms: ms(), Status: status})
	var refused struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(answer, &refused)
	if status != 200 || refused.Error.Code != "" {
		out.Steps = append(out.Steps, InletTestStep{Step: MessageRefused, Ms: ms(), Status: status, Code: refused.Error.Code})
		return out, nil
	}
	return s.awaitTest(ctx, out, began, ms, 2*time.Second)
}

// awaitTest waits for the message of a test to be kept among the messages
// of the inlet, and says what became of it and the document it made.
func (s *Store) awaitTest(ctx context.Context, out *InletTest, began time.Time, ms func() int64, wait time.Duration) (*InletTest, error) {
	until := time.Now().Add(wait)
	for {
		s.flushInletLog(ctx)
		var st, code, doc string
		err := s.db.QueryRowContext(ctx, "SELECT status, code, document FROM fado_inlet_messages WHERE inlet = ? AND at >= ? ORDER BY at DESC, seq DESC LIMIT 1",
			out.Inlet, began.UnixMilli()).Scan(&st, &code, &doc)
		if err == nil {
			out.Taken = st == MessageTaken
			out.Steps = append(out.Steps, InletTestStep{Step: st, Ms: ms(), Code: code})
			if doc != "" {
				out.Steps = append(out.Steps, InletTestStep{Step: "document", Ms: ms(), Document: doc})
			}
			return out, nil
		}
		if time.Now().After(until) || ctx.Err() != nil {
			out.Steps = append(out.Steps, InletTestStep{Step: "waited", Ms: ms(), Code: "no_message"})
			return out, nil
		}
		select {
		case <-ctx.Done():
		case <-time.After(250 * time.Millisecond):
		}
	}
}
