package notify

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/fado"
	"github.com/FadoDB/fadodb/fado/outbound"
)

// service stands for the push services of the phones: it takes what the
// server sends, checks that the server vouched for it as a push service
// does, and reads each message as the phone it is for.
type service struct {
	t   *testing.T
	srv *httptest.Server
	mu  sync.Mutex
	// phones by the path of their address; status is what the service
	// answers for a phone in place of 201, and got what each phone read.
	phones map[string]*handset
	status map[string]int
	got    map[string][]shown
	keys   map[string]bool
	clock  func() time.Time
}

type handset struct {
	key    *ecdh.PrivateKey
	secret []byte
}

// shown is a message as the people's page on a phone shows it.
type shown struct{ Title, Body, URL, Tag string }

func newService(t *testing.T, clock func() time.Time) *service {
	s := &service{t: t, phones: map[string]*handset{}, status: map[string]int{}, got: map[string][]shown{}, keys: map[string]bool{}, clock: clock}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/push/")
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		defer s.mu.Unlock()
		phone := s.phones[name]
		if phone == nil || r.Method != "POST" {
			w.WriteHeader(404)
			return
		}
		key, err := vouched(r.Header.Get("Authorization"), s.host(), s.clock())
		if err != nil {
			t.Errorf("the request for %s: %v", name, err)
			w.WriteHeader(403)
			return
		}
		s.keys[key] = true
		if r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("TTL") == "" {
			t.Errorf("the request for %s has the headers %v", name, r.Header)
		}
		if code := s.status[name]; code != 0 {
			w.WriteHeader(code)
			return
		}
		plain, err := decrypt(body, phone.key, phone.secret)
		if err != nil {
			t.Errorf("the phone %s cannot read its message: %v", name, err)
			w.WriteHeader(400)
			return
		}
		var m shown
		if err := json.Unmarshal(plain, &m); err != nil {
			t.Errorf("the phone %s read %s", name, plain)
		}
		s.got[name] = append(s.got[name], m)
		w.WriteHeader(201)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *service) host() string { return "http://" + s.srv.Listener.Addr().String() }

// phone makes a phone and answers what its browser would give a page.
func (s *service) phone(name string) fado.PhoneSubscription {
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		s.t.Fatal(err)
	}
	secret := make([]byte, 16)
	_, _ = rand.Read(secret)
	s.mu.Lock()
	s.phones[name] = &handset{key: key, secret: secret}
	s.mu.Unlock()
	return fado.PhoneSubscription{Endpoint: s.host() + "/push/" + name, P256dh: b64.EncodeToString(key.PublicKey().Bytes()), Auth: b64.EncodeToString(secret)}
}

func (s *service) answers(name string, code int) {
	s.mu.Lock()
	s.status[name] = code
	s.mu.Unlock()
}

// read answers what a phone read since it was last asked, as texts.
func (s *service) read(name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, m := range s.got[name] {
		out = append(out, m.Title+" | "+strings.ReplaceAll(m.Body, "\n", " / "))
	}
	delete(s.got, name)
	return strings.Join(out, " ;; ")
}

// postbox stands for a mail service: it keeps what it was given to
// send, each mail as one line.
type postbox struct {
	mu   sync.Mutex
	sent []string
	// fails is what the service answers in place of taking a mail.
	fails error
}

func (p *postbox) Send(ctx context.Context, m *Letter) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fails != nil {
		return p.fails
	}
	p.sent = append(p.sent, m.To+" ("+m.ToName+"): "+m.Subject+" | "+strings.ReplaceAll(m.Text, "\n", " / "))
	return nil
}
func (p *postbox) answers(err error) {
	p.mu.Lock()
	p.fails = err
	p.mu.Unlock()
}
func (p *postbox) read() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	sort.Strings(p.sent)
	out := strings.Join(p.sent, " ;; ")
	p.sent = nil
	return out
}

const expense = `{
  "name": "Expense",
  "title": "\"Expense of \" & owner",
  "variables": {
    "owner":  {"type": "text", "default": "USER()"},
    "amount": {"type": "number", "required": true},
    "what":   {"type": "text", "required": true},
    "sent":   {"type": "number"},
    "missed": {"type": "text"},
    "sms":    {"type": "text"}
  },
  "states": {"initial": "draft", "list": ["draft", "waiting", "escalated", "approved"], "final": ["approved"]},
  "transitions": [
    {"name": "file",     "from": "draft",     "to": "waiting"},
    {"name": "escalate", "from": "waiting",   "to": "escalated"},
    {"name": "approve",  "from": ["waiting", "escalated"], "to": "approved"}
  ],
  "rules": [
    {"on": "enter", "state": "waiting",
     "do": [{"action": "notify.push",
             "args": {"groups": ["\"approvers\""],
                      "title": "\"Expense of \" & owner",
                      "message": "owner & \" asks you to approve \" & TEXT(amount) & \": \" & what"},
             "into": {"sent": "sent", "missed": "missed"}},
            {"action": "notify.mail",
             "args": {"groups": ["\"approvers\""], "subject": "\"Expense of \" & owner", "body": "what"}},
            {"action": "notify.sms",
             "args": {"users": ["owner"], "message": "\"Filed.\""},
             "into": {"sms": "missed"}}]},
    {"on": "enter", "state": "escalated",
     "do": [{"action": "notify.push",
             "args": {"users": ["\"ann\"", "\"carol\""], "title": "\"Escalated\"", "message": "what"},
             "into": {"sent": "sent", "missed": "missed"}}]}
  ],
  "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE",
             "transition": {"file": "TRUE", "escalate": "TRUE", "approve": "TRUE"}}
}`

// The case of ADR-0118. Carol files an expense; Ann, Bob, Jan and Piotr
// approve, and so does an agent; Bob acts for Ann while she is away.
func TestTellsPeopleWhatWaitsForThem(t *testing.T) {
	ctx := context.Background()
	clock := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	svc := newService(t, now)
	sender, err := outbound.Allow(outbound.Options{Hosts: []string{svc.host()}})
	if err != nil {
		t.Fatal(err)
	}
	post := &postbox{}
	path := filepath.Join(t.TempDir(), "tell.fado")
	var tells *Notifier
	open := func() *fado.DB {
		t.Helper()
		tells = New(Options{Push: sender, Mail: post, Now: now})
		db, err := fado.Open(path, fado.Options{Users: true, Actions: tells.Actions(), PushServices: []string{svc.host()}, Now: now,
			Outbox: fado.OutboxOptions{Manual: true}, Links: fado.DocumentLinks{Document: "https://fado.acme.example/people.html#/{class}/{id}"}})
		if err != nil {
			t.Fatal(err)
		}
		tells.Serve(db)
		return db
	}
	db := open()
	defer func() { db.Close() }()

	olga := fado.As(fado.Principal{ID: "olga", Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators, fado.GroupDesigners}})
	as := func(id string) fado.Option { return fado.As(fado.Principal{ID: id, Kind: fado.ActorPerson}) }
	for _, u := range []fado.User{
		{ID: "olga", Kind: fado.ActorPerson, Name: "Olga Head", System: []string{fado.GroupAdministrators, fado.GroupDesigners}},
		{ID: "carol", Kind: fado.ActorPerson, Name: "Carol Field", Email: "carol@acme.example"},
		{ID: "ann", Kind: fado.ActorPerson, Name: "Ann Nowak", Groups: []string{"approvers"}, Email: "ann@acme.example", Mobile: "+48 601 200 300"},
		{ID: "bob", Kind: fado.ActorPerson, Name: "Bob Reed", Groups: []string{"approvers"}},
		{ID: "jan", Kind: fado.ActorPerson, Name: "Jan Kowalski", Groups: []string{"approvers"}, Email: "jan@acme.example"},
		{ID: "piotr", Kind: fado.ActorPerson, Groups: []string{"approvers"}},
		{ID: "ewa", Kind: fado.ActorPerson, Groups: []string{"approvers"}, Email: "ewa@acme.example"},
		{ID: "ap-agent", Kind: fado.ActorAgent, Groups: []string{"approvers"}},
	} {
		if _, err := db.CreateUser(ctx, u, olga); err != nil {
			t.Fatal(err)
		}
	}
	// Ewa left the company: a disabled user is told nothing, and is not
	// counted as missed.
	off := true
	if _, err := db.SetUser(ctx, "ewa", fado.UserEdit{Disabled: &off}, olga); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DefineClass(ctx, []byte(expense), olga); err != nil {
		t.Fatal(err)
	}

	// A person's addresses are the person's and an administrator's.
	if u, _ := db.GetUser(ctx, "ann", as("jan")); u.Mobile != "" || u.Email == "" {
		t.Errorf("Jan reads of Ann: mobile %q, e-mail %q", u.Mobile, u.Email)
	}
	if u, _ := db.GetUser(ctx, "ann", as("ann")); u.Mobile != "+48601200300" {
		t.Errorf("Ann reads her mobile as %q", u.Mobile)
	}
	if list, _ := db.Users(ctx, fado.UserFilter{Group: "approvers"}, olga); len(list) != 6 || list[0].ID != "ann" || list[0].Mobile == "" {
		t.Errorf("Olga, an administrator, lists %d approvers, Ann first with her mobile: %+v", len(list), list[0])
	}

	// Each adds the phone in their pocket; Piotr has none.
	phones := map[string]*fado.Phone{}
	for _, who := range []string{"ann", "bob", "jan", "carol"} {
		p, err := db.AddPhone(ctx, svc.phone(who), who+"'s phone", as(who))
		if err != nil {
			t.Fatal(err)
		}
		phones[who] = p
	}
	if p := phones["ann"]; p.User != "ann" || p.Label != "ann's phone" || p.Service != "127.0.0.1" || p.AddedAt != clock.Unix() {
		t.Errorf("Ann's phone is %+v", p)
	}
	key, err := db.PushKey(ctx, as("ann"))
	if err != nil || len(key) != 87 {
		t.Fatalf("the public key of the pushes: %q, %v", key, err)
	}
	// Bob acts for Ann, on every class, until it is withdrawn.
	if _, err := db.Create(ctx, fado.SubstitutionClass, fado.Values{"by": "bob"}, as("ann")); err != nil {
		t.Fatal(err)
	}
	// Jan wants no mail: a message on it goes to his phone, unless the
	// same rule sends him one there already. Carol wants nothing on her
	// phone: what would go there goes to her mail.
	if u, err := db.SetChannels(ctx, []string{"mail"}, as("jan")); err != nil || fmt.Sprint(u.Quiet) != "[mail]" {
		t.Fatalf("Jan turns mail off: %v, %v", u, err)
	}
	if _, err := db.SetChannels(ctx, []string{"push"}, as("carol")); err != nil {
		t.Fatal(err)
	}

	doc, err := db.Create(ctx, "Expense", fado.Values{"amount": 120, "what": "a train ticket"}, as("carol"))
	if err != nil {
		t.Fatal(err)
	}
	file := func(id string) *fado.Document {
		t.Helper()
		if _, err := db.Transition(ctx, "Expense", id, "file", nil, as("carol")); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Drain(ctx, olga); err != nil {
			t.Fatal(err)
		}
		d, err := db.Get(ctx, "Expense", id, olga)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	after := file(doc.ID)
	const said = "Expense of carol | carol asks you to approve 120: a train ticket"
	for who, want := range map[string]string{"ann": said, "bob": said + " / Also for Ann Nowak.", "jan": said, "carol": ""} {
		if got := svc.read(who); got != want {
			t.Errorf("%s's phone shows %q, want %q", who, got, want)
		}
	}
	if got, want := fmt.Sprint(after.Values["sent"], "|", after.Values["missed"]), "3|ap-agent: not a person; piotr: no phone"; got != want {
		t.Errorf("the push reached %s, want %s", got, want)
	}
	// The mail of the same rule: Ann gets hers; Bob has no e-mail and
	// no other way than the phone, where the rule told him already; so
	// has Jan, who turned mail off.
	if got, want := post.read(), "ann@acme.example (Ann Nowak): Expense of carol | a train ticket /  / https://fado.acme.example/people.html#/Expense/"+doc.ID; got != want {
		t.Errorf("the mails are %q, want %q", got, want)
	}
	// A channel nobody set up on this server: the action ran, and says so.
	if got := fmt.Sprint(after.Values["sms"]); got != "everybody: Send SMS is not set up on this server" {
		t.Errorf("Send SMS answers %q", got)
	}
	if len(svc.keys) != 1 || !svc.keys[key] {
		t.Errorf("the requests were vouched for with %v, and the phones were given %s", svc.keys, key)
	}

	// A tap opens the document, and a phone shows one message for it.
	second, _ := db.Create(ctx, "Expense", fado.Values{"amount": 80, "what": "a taxi"}, as("carol"))
	svc.answers("jan", 503)
	file(second.ID)
	svc.mu.Lock()
	first := svc.got["ann"]
	svc.mu.Unlock()
	if len(first) != 1 || first[0].URL != "https://fado.acme.example/people.html#/Expense/"+second.ID || first[0].Tag != "Expense:"+second.ID {
		t.Errorf("Ann's phone was sent %+v", first)
	}
	// Jan's push service gave no answer. The action waits to be tried
	// again; Ann and Bob, reached at the first attempt, are not told
	// twice.
	queued, _ := db.Outbox(ctx, fado.OutboxFilter{}, olga)
	waits := 0
	for _, q := range queued {
		if q.Status == "pending" {
			waits++
		}
	}
	if waits != 3 {
		// The push, and behind it the two other actions of the rule: the
		// actions of one document run in their order.
		t.Errorf("%d actions wait, want the push that is tried again and the two behind it", waits)
	}
	svc.read("ann")
	svc.read("bob")
	svc.answers("jan", 0)
	clock = clock.Add(time.Hour)
	if _, err := db.Drain(ctx, olga); err != nil {
		t.Fatal(err)
	}
	again, _ := db.Get(ctx, "Expense", second.ID, olga)
	if got := svc.read("ann") + svc.read("bob"); got != "" {
		t.Errorf("at the second attempt Ann and Bob were told again: %s", got)
	}
	if got := svc.read("jan"); got != "Expense of carol | carol asks you to approve 80: a taxi" {
		t.Errorf("Jan's phone shows %q after the second attempt", got)
	}
	if got := fmt.Sprint(again.Values["sent"]); got != "3" {
		t.Errorf("the push reached %s after the second attempt, want 3", got)
	}
	post.read()

	// Escalated, to Ann and to Carol by name. Bob is told for Ann. Carol
	// turned her phone off: hers goes to her mail. Bob's phone is gone:
	// the server forgets it, and he is missed.
	svc.answers("bob", 410)
	if _, err := db.Transition(ctx, "Expense", second.ID, "escalate", nil, as("carol")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Drain(ctx, olga); err != nil {
		t.Fatal(err)
	}
	esc, _ := db.Get(ctx, "Expense", second.ID, olga)
	if got, want := fmt.Sprint(esc.Values["sent"], "|", esc.Values["missed"]), "2|bob: no phone"; got != want {
		t.Errorf("the escalation reached %s, want %s", got, want)
	}
	if got := svc.read("ann"); got != "Escalated | a taxi" {
		t.Errorf("Ann's phone shows %q", got)
	}
	if got := post.read(); got != "carol@acme.example (Carol Field): Escalated | a taxi /  / https://fado.acme.example/people.html#/Expense/"+second.ID {
		t.Errorf("Carol's mail is %q", got)
	}
	if list, err := db.Phones(ctx, "bob", olga); err != nil || len(list) != 0 {
		t.Errorf("Bob's phones after the push service said his is gone: %v, %v", list, err)
	}

	// What a person keeps holds across a restart of the server: the
	// phones, the channels, and the key the phones were added under.
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = open()
	if again, err := db.PushKey(ctx, as("ann")); err != nil || again != key {
		t.Errorf("the key after a restart is %s, %v; the phones were added under %s", again, err, key)
	}
	if list, err := db.Phones(ctx, "", as("ann")); err != nil || len(list) != 1 || list[0].ID != phones["ann"].ID || list[0].ReachedAt == 0 {
		t.Errorf("Ann's phones after a restart: %+v, %v", list, err)
	}
	if u, _ := db.GetUser(ctx, "jan", as("jan")); fmt.Sprint(u.Quiet) != "[mail]" {
		t.Errorf("Jan's channels after a restart: %v", u.Quiet)
	}
	third, _ := db.Create(ctx, "Expense", fado.Values{"amount": 5, "what": "a coffee"}, as("carol"))
	file(third.ID)
	if got := svc.read("ann"); got != "Expense of carol | carol asks you to approve 5: a coffee" {
		t.Errorf("after a restart Ann's phone shows %q", got)
	}
}

// What a person may do with their phones and channels, and what nobody
// may.
func TestPhonesAndChannelsAreThePersonsOwn(t *testing.T) {
	ctx := context.Background()
	svc := newService(t, time.Now)
	sender, err := outbound.Allow(outbound.Options{Hosts: []string{svc.host()}})
	if err != nil {
		t.Fatal(err)
	}
	tells := New(Options{Push: sender})
	db, err := fado.Open(filepath.Join(t.TempDir(), "own.fado"), fado.Options{Users: true, Actions: tells.Actions(), PushServices: []string{svc.host()}})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tells.Serve(db)
	olga := fado.As(fado.Principal{ID: "olga", Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators}})
	as := func(id string) fado.Option { return fado.As(fado.Principal{ID: id, Kind: fado.ActorPerson}) }
	for _, u := range []fado.User{{ID: "olga", Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators}}, {ID: "ann", Kind: fado.ActorPerson}, {ID: "jan", Kind: fado.ActorPerson}, {ID: "bot", Kind: fado.ActorService}} {
		if _, err := db.CreateUser(ctx, u, olga); err != nil {
			t.Fatal(err)
		}
	}
	code := func(err error) string {
		var e *fado.Error
		if err == nil {
			return ""
		}
		if errors.As(err, &e) {
			return e.Code
		}
		return err.Error()
	}
	sub := svc.phone("ann")
	// A phone's address is one of a push service, and no other.
	for name, bad := range map[string]fado.PhoneSubscription{
		"a host that is no push service": {Endpoint: "https://evil.example/push/x", P256dh: sub.P256dh, Auth: sub.Auth},
		"the machine's own metadata":     {Endpoint: "http://169.254.169.254/latest", P256dh: sub.P256dh, Auth: sub.Auth},
		"a key that is no point":         {Endpoint: sub.Endpoint, P256dh: "AAAA", Auth: sub.Auth},
		"a secret of another length":     {Endpoint: sub.Endpoint, P256dh: sub.P256dh, Auth: "AAAA"},
	} {
		if _, err := db.AddPhone(ctx, bad, "", as("ann")); code(err) != "bad_value" {
			t.Errorf("%s was added as a phone: %v", name, err)
		}
	}
	if _, err := db.AddPhone(ctx, sub, "", as("bot")); code(err) != "forbidden" {
		t.Errorf("a service added a phone: %v", err)
	}
	if _, err := db.AddPhone(ctx, sub, "", fado.As(fado.Principal{ID: "jan", Kind: fado.ActorPerson, For: "ann"})); code(err) != "forbidden" {
		t.Errorf("Jan added a phone for Ann: %v", err)
	}
	first, err := db.AddPhone(ctx, sub, "Ann's iPhone", as("ann"))
	if err != nil {
		t.Fatal(err)
	}
	// The same phone again is the same phone.
	if again, err := db.AddPhone(ctx, sub, "Ann's iPhone 15", as("ann")); err != nil || again.ID != first.ID || again.Label != "Ann's iPhone 15" {
		t.Errorf("the same phone added again: %+v, %v", again, err)
	}
	if _, err := db.Phones(ctx, "ann", as("jan")); code(err) != "forbidden" {
		t.Errorf("Jan lists Ann's phones: %v", err)
	}
	if err := db.RemovePhone(ctx, first.ID, as("jan")); code(err) != "unknown_phone" {
		t.Errorf("Jan removes Ann's phone: %v", err)
	}
	// Jan signs in on the phone Ann used: one browser, one subscription,
	// and it is his from now on.
	if moved, err := db.AddPhone(ctx, sub, "the shared tablet", as("jan")); err != nil || moved.ID != first.ID || moved.User != "jan" {
		t.Errorf("the phone under Jan: %+v, %v", moved, err)
	}
	if list, _ := db.Phones(ctx, "", as("ann")); len(list) != 0 {
		t.Errorf("Ann still has %d phones", len(list))
	}
	// One way to reach a person always stays.
	if _, err := db.SetChannels(ctx, []string{"push"}, as("jan")); code(err) != "bad_value" {
		t.Errorf("Jan, reached on his phone alone, turned it off: %v", err)
	}
	if _, err := db.SetChannels(ctx, []string{"fax"}, as("jan")); code(err) != "bad_value" {
		t.Errorf("fax was taken for a channel: %v", err)
	}
	if u, err := db.SetChannels(ctx, []string{"sms", "mail", "sms"}, as("jan")); err != nil || fmt.Sprint(u.Quiet) != "[mail sms]" {
		t.Errorf("Jan turns mail and SMS off: %v, %v", u, err)
	}
	if u, err := db.SetChannels(ctx, nil, as("jan")); err != nil || len(u.Quiet) != 0 {
		t.Errorf("Jan turns every channel on again: %v, %v", u, err)
	}
	// An administrator removes anybody's phone, and gives the addresses.
	if err := db.RemovePhone(ctx, first.ID, olga); err != nil {
		t.Error(err)
	}
	slack := "U04ANN2QX"
	if u, err := db.SetUser(ctx, "ann", fado.UserEdit{Slack: &slack}, olga); err != nil || u.Slack != slack {
		t.Errorf("Olga gives Ann's Slack id: %v, %v", u, err)
	}
	mobile := "601200300"
	if _, err := db.SetUser(ctx, "ann", fado.UserEdit{Mobile: &mobile}, olga); code(err) != "bad_value" {
		t.Errorf("a mobile number without its country was taken: %v", err)
	}
	if _, err := db.SetUser(ctx, "bot", fado.UserEdit{Slack: &slack}, olga); code(err) != "bad_value" {
		t.Errorf("a service was given a Slack id: %v", err)
	}
	changes, err := db.UserChanges(ctx, "ann", olga)
	var what []string
	for _, c := range changes {
		what = append(what, c.What)
	}
	if got := strings.Join(what, " "); err != nil || got != "created phone_added changed" {
		t.Errorf("the changes of Ann are %q, %v", got, err)
	}
}

// A server that was not told its own address still says where a
// document opens within its pages (ADR-0118, item 8, with ADR-0111). A
// message to a phone then carries that address: the device got its
// subscription from one of those pages, and makes the address whole
// from where it stands, so a tap opens the document. A mail has no place
// to stand, and carries no link, as before.
func TestAPhoneOpensTheDocumentOfAServerWithNoAddress(t *testing.T) {
	ctx := context.Background()
	clock := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	svc := newService(t, now)
	sender, err := outbound.Allow(outbound.Options{Hosts: []string{svc.host()}})
	if err != nil {
		t.Fatal(err)
	}
	olga := fado.As(fado.Principal{ID: "olga", Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators, fado.GroupDesigners}})
	as := func(id string) fado.Option { return fado.As(fado.Principal{ID: id, Kind: fado.ActorPerson}) }
	// told opens a database with the links given, files an expense of
	// Carol's, and answers what Ann's phone and her mail were sent.
	told := func(name string, links fado.DocumentLinks) (shown, string, string) {
		t.Helper()
		post := &postbox{}
		tells := New(Options{Push: sender, Mail: post, Now: now})
		db, err := fado.Open(filepath.Join(t.TempDir(), name+".fado"), fado.Options{Users: true, Actions: tells.Actions(), PushServices: []string{svc.host()}, Now: now,
			Outbox: fado.OutboxOptions{Manual: true}, Links: links})
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		tells.Serve(db)
		for _, u := range []fado.User{
			{ID: "olga", Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators, fado.GroupDesigners}},
			{ID: "carol", Kind: fado.ActorPerson, Name: "Carol Field"},
			{ID: "ann", Kind: fado.ActorPerson, Name: "Ann Nowak", Groups: []string{"approvers"}, Email: "ann@acme.example"},
		} {
			if _, err := db.CreateUser(ctx, u, olga); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.DefineClass(ctx, []byte(expense), olga); err != nil {
			t.Fatal(err)
		}
		if _, err := db.AddPhone(ctx, svc.phone(name), "Ann's phone", as("ann")); err != nil {
			t.Fatal(err)
		}
		doc, err := db.Create(ctx, "Expense", fado.Values{"amount": 120, "what": "FV/2026 a ticket"}, as("carol"), fado.WithID("FV/2026/12 7"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Transition(ctx, "Expense", doc.ID, "file", nil, as("carol")); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Drain(ctx, olga); err != nil {
			t.Fatal(err)
		}
		svc.mu.Lock()
		got := svc.got[name]
		delete(svc.got, name)
		svc.mu.Unlock()
		if len(got) != 1 {
			t.Fatalf("%s: Ann's phone was sent %d messages: %+v", name, len(got), got)
		}
		return got[0], post.read(), doc.ID
	}

	// The pages alone: the phone is sent the address within them, the id
	// escaped as a part of a path is, and the mail no link.
	phone, mail, id := told("within", fado.DocumentLinks{Within: "people.html#/{class}/{id}"})
	if phone.URL != "people.html#/Expense/FV%2F2026%2F12%207" || phone.Tag != "Expense:"+id {
		t.Errorf("a server with no address sent the phone the address %q under %q", phone.URL, phone.Tag)
	}
	if mail != "ann@acme.example (Ann Nowak): Expense of carol | FV/2026 a ticket" {
		t.Errorf("a server with no address sent the mail %q", mail)
	}
	// The server's address known, the link is whole on both, as before.
	phone, mail, _ = told("whole", fado.DocumentLinks{Document: "https://fado.acme.example/people.html#/{class}/{id}", Within: "people.html#/{class}/{id}"})
	if phone.URL != "https://fado.acme.example/people.html#/Expense/FV%2F2026%2F12%207" {
		t.Errorf("a server with its address sent the phone the address %q", phone.URL)
	}
	if !strings.HasSuffix(mail, " / https://fado.acme.example/people.html#/Expense/FV%2F2026%2F12%207") {
		t.Errorf("a server with its address sent the mail %q", mail)
	}
	// Neither given, the phone is sent no address, and the page opens.
	if phone, _, _ = told("none", fado.DocumentLinks{}); phone.URL != "" {
		t.Errorf("a server that says nowhere a document opens sent the phone the address %q", phone.URL)
	}
}
