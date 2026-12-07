package cli

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/mail"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// relay stands for a mail server on this machine: it speaks SMTP, signs
// in whoever gives the user fado and the password it was made with, and
// keeps what it took.
type relay struct {
	ln       net.Listener
	password string
	mu       sync.Mutex
	got      []letter
}

type letter struct{ from, to, user, subject, text string }

func newRelay(t *testing.T, password string) *relay {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r := &relay{ln: ln, password: password}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go r.serve(conn)
		}
	}()
	return r
}

func (r *relay) read() []letter {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.got
	r.got = nil
	return out
}

func (r *relay) serve(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	tp := textproto.NewConn(conn)
	say := func(line string) { _ = tp.PrintfLine("%s", line) }
	say("220 mail.acme.example ESMTP")
	var one letter
	for {
		line, err := tp.ReadLine()
		if err != nil {
			return
		}
		verb, rest, _ := strings.Cut(line, " ")
		switch strings.ToUpper(verb) {
		case "EHLO", "HELO":
			if r.password != "" {
				say("250-mail.acme.example")
				say("250 AUTH PLAIN")
			} else {
				say("250 mail.acme.example")
			}
		case "AUTH":
			_, first, _ := strings.Cut(rest, " ")
			raw, _ := base64.StdEncoding.DecodeString(first)
			parts := strings.Split(string(raw), "\x00")
			if len(parts) != 3 || parts[1] != "fado" || parts[2] != r.password {
				say("535 5.7.8 Authentication credentials invalid")
				continue
			}
			one.user = parts[1]
			say("235 2.7.0 Authentication successful")
		case "MAIL":
			one.from = strings.Trim(rest[len("FROM:"):], "<>")
			say("250 2.1.0 Ok")
		case "RCPT":
			one.to = strings.Trim(rest[len("TO:"):], "<>")
			say("250 2.1.5 Ok")
		case "DATA":
			say("354 End data with <CR><LF>.<CR><LF>")
			raw, err := io.ReadAll(tp.DotReader())
			if err != nil {
				return
			}
			if m, err := mail.ReadMessage(strings.NewReader(string(raw))); err == nil {
				body, _ := io.ReadAll(m.Body)
				one.subject, one.text = m.Header.Get("Subject"), strings.TrimSpace(strings.ReplaceAll(string(body), "\r\n", "\n"))
			}
			r.mu.Lock()
			r.got = append(r.got, one)
			r.mu.Unlock()
			one = letter{user: one.user}
			say("250 2.0.0 Ok: queued")
		case "QUIT":
			say("221 2.0.0 Bye")
			return
		default:
			say("502 5.5.2 Command not recognized")
		}
	}
}

// The server sends mail the way its settings say (ADR-0118, item 12):
// here through a mail server of the client's own, signed in to with a
// password that is a secret of the server. A rule's Send mail on a
// state's door then reaches a person's e-mail.
func TestAServerSendsMail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "acme.fado")
	for _, args := range [][]string{
		{"init", path},
		{"user", "add", "olga", "--kind", "person", "--system", "administrators", "--system", "designers", "--db", path},
		{"user", "add", "ann", "--kind", "person", "--group", "approvers", "--db", path},
		{"user", "add", "piotr", "--kind", "person", "--group", "approvers", "--db", path},
	} {
		if code, _, said := tool(args...); code != 0 {
			t.Fatalf("fadodb %s: %d\n%s", strings.Join(args, " "), code, said)
		}
	}
	code, olga, said := tool("key", "new", "olga", "--db", path)
	if code != 0 {
		t.Fatalf("key new olga: %d\n%s", code, said)
	}
	olga = strings.TrimSpace(olga)

	post := newRelay(t, "the-password")
	settings := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(settings, []byte(`{"notify": {"push": false, "mail": {"from": "FadoDB at Acme <fado@acme.example>", "smtp": "`+post.ln.Addr().String()+`", "user": "fado"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	secrets := t.TempDir()
	client := &http.Client{}
	var addr string
	send := func(command, object string) map[string]any {
		t.Helper()
		code, body := ask(t, client, "POST", "http://"+addr+"/v1/"+command, olga, object)
		var out map[string]any
		if json.Unmarshal([]byte(body), &out) != nil || code != 200 {
			t.Fatalf("%s %s: %d %s", command, object, code, body)
		}
		return out
	}
	// outbox answers the actions of a document, once none of them is
	// due and not yet tried.
	outbox := func(id string, tried int) []map[string]any {
		t.Helper()
		for range 500 {
			var out []map[string]any
			settled := true
			for _, q := range send("outbox", `{"class": "Leave", "id": "`+id+`"}`)["actions"].([]any) {
				q := q.(map[string]any)
				out = append(out, q)
				if q["status"] == "pending" && int(q["attempts"].(float64)) < tried {
					settled = false
				}
			}
			if settled && len(out) > 0 {
				return out
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("the action of the door was not tried in ten seconds")
		return nil
	}

	// The password is not there yet: the server says so when it starts,
	// and a mail waits, with words that hold no secret.
	var stop func() int
	var told *buffer
	addr, told, stop = serving(t, path, "--listen", "127.0.0.1:0", "--settings", settings, "--secrets-dir", secrets)
	want := "it sends mail through the mail server " + post.ln.Addr().String() + ", from fado@acme.example; SMS, Slack, Teams and Google Chat are not set up, and the settings turn Send to the phone off"
	if !strings.Contains(told.String(), want) {
		t.Errorf("the server does not say how it sends mail; want %q in:\n%s", want, told)
	}
	if !strings.Contains(told.String(), "Send mail reads the secret password of mail, and") || !strings.Contains(told.String(), "no mail is sent until the secret is there") {
		t.Errorf("the server does not say that the password of the mail is missing:\n%s", told)
	}
	for _, a := range send("list_actions", `{}`)["actions"].([]any) {
		if a := a.(map[string]any); strings.HasPrefix(a["name"].(string), "notify.") && a["available"] != (a["name"] == "notify.mail") {
			t.Errorf("the catalogue says of %s: available %v", a["name"], a["available"])
		}
	}
	send("set_user", `{"id": "ann", "name": "Ann Nowak", "email": "ann@acme.example"}`)
	send("define_class", `{"definition": {"name": "Leave",
	  "variables": {"who": {"type": "text", "default": "USER()"}, "sent": {"type": "number"}, "missed": {"type": "text"}},
	  "states": {"initial": "draft", "list": ["draft", "waiting"]},
	  "transitions": [{"name": "file", "from": "draft", "to": "waiting"}],
	  "rules": [{"on": "enter", "state": "waiting", "do": [{"action": "notify.mail",
	    "args": {"groups": ["\"approvers\""], "subject": "\"Leave of \" & who", "body": "\"It waits for you.\""},
	    "into": {"sent": "sent", "missed": "missed"}}]}],
	  "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE", "transition": {"file": "TRUE"}}}}`)
	file := func() string {
		t.Helper()
		id := send("create", `{"class": "Leave"}`)["document"].(map[string]any)["id"].(string)
		send("transition", `{"class": "Leave", "id": "`+id+`", "transition": "file"}`)
		return id
	}
	first := file()
	rows := outbox(first, 1)
	if len(rows) != 1 || rows[0]["status"] != "pending" || !strings.Contains(rows[0]["error_message"].(string), "Send mail reads the password of the mail server") {
		t.Errorf("with no password, the outbox holds %v", rows)
	}
	if got := post.read(); len(got) != 0 {
		t.Errorf("with no password, the mail server took %v", got)
	}
	stop()

	// The password in the server's directory of secrets, as a
	// connection's is kept: mail/password.
	if err := os.MkdirAll(filepath.Join(secrets, "mail"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(secrets, "mail", "password"), []byte("the-password\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	addr, told, _ = serving(t, path, "--listen", "127.0.0.1:0", "--settings", settings, "--secrets-dir", secrets)
	if strings.Contains(told.String(), "no mail is sent until") {
		t.Errorf("with the password there, the server still says it is missing:\n%s", told)
	}
	// The mail that waited goes out at its next attempt.
	rows = outbox(first, 99)
	if len(rows) != 1 || rows[0]["status"] != "done" {
		t.Fatalf("with the password there, the mail that waited: %v", rows)
	}
	if got := post.read(); len(got) != 1 || got[0].to != "ann@acme.example" {
		t.Errorf("the mail that waited: the mail server took %+v", got)
	}
	second := file()
	rows = outbox(second, 99)
	if len(rows) != 1 || rows[0]["status"] != "done" {
		t.Fatalf("with the password there, the outbox holds %v", rows)
	}
	got := post.read()
	if len(got) != 1 || got[0].user != "fado" || got[0].from != "fado@acme.example" || got[0].to != "ann@acme.example" || got[0].subject != "Leave of olga" || got[0].text != "It waits for you." {
		t.Errorf("the mail server took %+v", got)
	}
	doc := send("get", `{"class": "Leave", "id": "`+second+`"}`)["document"].(map[string]any)["values"].(map[string]any)
	if doc["sent"] != float64(1) || doc["missed"] != "piotr: no address" {
		t.Errorf("Send mail answered sent %v, missed %v", doc["sent"], doc["missed"])
	}
}

// The sending service is one more host the server calls, and it is
// called with a key that is a secret of the server: without the key no
// request leaves the machine.
func TestAServerSaysHowItSendsThroughTheService(t *testing.T) {
	path := filepath.Join(t.TempDir(), "acme.fado")
	if code, _, said := tool("init", path); code != 0 {
		t.Fatalf("init: %d\n%s", code, said)
	}
	settings := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(settings, []byte(`{"notify": {"mail": {"from": "fado@acme.example", "service": "mailersend"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, told, _ := serving(t, path, "--listen", "127.0.0.1:0", "--settings", settings)
	for _, want := range []string{
		"it sends to the phones people add, through the push services of their makers, and mail through MailerSend, from fado@acme.example; SMS, Slack, Teams and Google Chat are not set up",
		"Send mail reads the secret key of mail, and",
		"FADODB_SECRET_MAIL__KEY",
	} {
		if !strings.Contains(told.String(), want) {
			t.Errorf("the server does not say %q:\n%s", want, told)
		}
	}
}

// The chapter on telling people shows the settings of the mail both
// ways, and the server reads them as shown.
func TestTheChapterShowsTheSettingsOfTheMail(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "manual", "telling-people.md"))
	if err != nil {
		t.Fatal(err)
	}
	// On Windows the file is checked out with the line ends of Windows.
	chapter := strings.ReplaceAll(string(raw), "\r\n", "\n")
	s, err := parseSettings([]byte(fenceAfter(t, chapter, "<!-- mail through the service -->")))
	if err != nil || s.mail == nil || s.mail.service != mailService || s.mail.from.Email != "fado@acme.example" {
		t.Errorf("the chapter's settings for the sending service: %+v, %v", s, err)
	}
	s, err = parseSettings([]byte(fenceAfter(t, chapter, "<!-- mail through a mail server -->")))
	if err != nil || s.mail == nil || s.mail.smtp != "smtp.acme.example:587" || s.mail.user != "fado" {
		t.Errorf("the chapter's settings for a mail server: %+v, %v", s, err)
	}
	// Where the chapter says the secrets are is where the server looks.
	for _, name := range []string{"key", "password"} {
		if file := "`" + secretFile(mailSecrets, name) + "`"; !strings.Contains(chapter, file) {
			t.Errorf("the chapter does not name the file %s", file)
		}
		if v := "`" + secretVariable(mailSecrets, name) + "`"; !strings.Contains(chapter, v) {
			t.Errorf("the chapter does not name the variable %s", v)
		}
	}
}
