// Package notify carries out the six actions that tell people what
// waits for them (ADR-0118): Send mail, Send SMS, Send Slack, Send
// Teams, Send Google Chat and Send to the phone. The engine brings their
// definitions to every database; a program that wants them carried out
// gives Open the functions of this package, as fadodb serve does:
//
//	tells := notify.New(notify.Options{Push: sender, Contact: "https://fado.acme.example"})
//	db, err := fado.Open(path, fado.Options{Users: true, Actions: tells.Actions()})
//	tells.Serve(db)
//
// An action names people and groups. This package finds each person,
// whoever acts for them at this moment, and where each is reached; it
// honours the channels a person turned off; it sends nobody the same
// message twice, however often the action is tried again; and it answers
// how many people were reached and who was missed, with why.
//
// A channel is carried out only when the program set it up: Actions
// holds no function for the others, and the engine then lets their
// actions run, reach nobody and say that the channel is not set up on
// this server. Today the package sends to phones and sends mail, through
// the sending service MailerSend or a mail server of the client's own;
// the other four channels are named here and sent by nothing yet.
package notify

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/FadoDB/fadodb/fado"
)

// The channels, as the engine names them.
const (
	Push  = "push"
	Teams = "teams"
	Slack = "slack"
	Chat  = "chat"
	Mail  = "mail"
	SMS   = "sms"
)

// order is the order in which a message that a person turned off looks
// for the next channel (ADR-0118, item 9).
var order = []string{Push, Teams, Slack, Chat, Mail, SMS}

// PushServices are the hosts of the push services the phones of people
// name, as entries of package fado/outbound: Google's, Mozilla's,
// Apple's and Microsoft's. A program lets the requests of Options.Push
// go to these and gives fado.Options.PushServices the same list, or
// leaves that nil for the same.
func PushServices() []string {
	return []string{"fcm.googleapis.com", ".push.services.mozilla.com", ".push.apple.com", ".notify.windows.com"}
}

// Options say which channels a program carries out, and with what.
type Options struct {
	// Push sends the requests to the push services of the phones: the
	// sender of package fado/outbound, made for the hosts of
	// PushServices. Nil, nothing is sent to a phone.
	Push fado.Outbound
	// Contact is whom a push service may write to about the pushes of
	// this server, as the standard asks: the address people reach the
	// server at, or a mailto: address.
	Contact string
	// Mail sends the mails: MailerSend or SMTP of this package, or a
	// Mailer of the program's own. Nil, no mail is sent.
	Mail Mailer
	// Now is the clock; time.Now when nil.
	Now func() time.Time
}

// channel is one way a message reaches a person.
type channel interface {
	// has reports whether the person can be reached this way.
	has(r *fado.Reach) bool
	// send sends the message to the person. It answers the phones that
	// took it, for a push; errLater when asking again may help; a
	// *broken when the channel sends nothing for anybody; and any other
	// error for a refusal of this person, whose words say why.
	send(ctx context.Context, db *fado.DB, r *fado.Reach, m message) ([]string, error)
}

// Notifier carries the actions out for one database.
type Notifier struct {
	opts Options
	db   atomic.Pointer[fado.DB]
	// chans are the channels that are set up, by name.
	chans map[string]channel

	mu     sync.Mutex
	signer *signer
}

// New makes what carries the actions out. Its functions answer "no
// reply", to be asked again, until Serve gives it the database.
func New(o Options) *Notifier {
	if o.Contact == "" {
		o.Contact = "https://fadodb.org"
	}
	n := &Notifier{opts: o, chans: map[string]channel{}}
	if o.Push != nil {
		n.chans[Push] = pushes{n}
	}
	if o.Mail != nil {
		n.chans[Mail] = mails{n}
	}
	return n
}

// Serve gives the notifier the database the actions were given to.
func (n *Notifier) Serve(db *fado.DB) { n.db.Store(db) }

// Channels are the channels this notifier sends on, in the order of
// item 9.
func (n *Notifier) Channels() []string {
	var out []string
	for _, c := range order {
		if n.sends(c) {
			out = append(out, c)
		}
	}
	return out
}

// sends reports whether the notifier sends on a channel.
func (n *Notifier) sends(channel string) bool { return n.chans[channel] != nil }

// Actions are the functions to give fado.Open under Options.Actions:
// one for each channel that is set up.
func (n *Notifier) Actions() map[string]fado.ActionFunc {
	out := map[string]fado.ActionFunc{}
	for _, c := range n.Channels() {
		channel := c
		out["notify."+channel] = func(ctx context.Context, call *fado.ActionCall) (fado.Values, error) {
			return n.tell(ctx, channel, call)
		}
	}
	return out
}

func (n *Notifier) now() time.Time {
	if n.opts.Now != nil {
		return n.opts.Now()
	}
	return time.Now()
}

// message is what one action says, before it is written for a channel.
type message struct {
	// title is the title of a push and the subject of a mail; text the
	// message, or the body of a mail.
	title, text string
	// also says for whom the receiver is told, when they act for
	// somebody (item 7); "" for one who is told for themselves alone.
	also string
	// link opens the document; "" when the server has no address.
	link string
	// within is the document's address within the server's own pages,
	// when the server has no address: a phone alone is sent it, since
	// the device got its subscription from one of those pages and makes
	// the address whole from where it stands. A mail cannot.
	within string
	// tag names the document, so that a phone shows one message for it.
	tag string
}

// receiver is one person an action tells.
type receiver struct {
	id string
	// named says the action names them, by id or through a group; a
	// person who is told only because they act for somebody is not.
	named bool
	// acts are the names of the people they are told for (item 7).
	acts []string
}

// names reads what an action was given under users or groups: a list
// whose every element is a text, or a list of texts. A name is told
// once, however often it is given.
func names(given any) []string {
	var out []string
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case string:
			if t := strings.TrimSpace(v); t != "" {
				out = append(out, t)
			}
		case []any:
			for _, e := range v {
				walk(e)
			}
		case []string:
			for _, e := range v {
				walk(e)
			}
		case json.RawMessage:
			// A json argument travels as it was written out.
			var read any
			if json.Unmarshal(v, &read) == nil {
				walk(read)
			}
		}
	}
	walk(given)
	return out
}

func text(given any) string {
	s, _ := given.(string)
	return strings.TrimSpace(s)
}

// cut shortens a text to at most n bytes, at a whole character.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n-3]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s + "…"
}

// tell carries one action out: the function behind every channel.
func (n *Notifier) tell(ctx context.Context, channel string, call *fado.ActionCall) (fado.Values, error) {
	db := n.db.Load()
	if db == nil {
		return nil, errors.New("the database is not open yet")
	}
	m := message{title: text(call.Args["title"]), text: text(call.Args["message"])}
	if channel == Mail {
		m.title, m.text = text(call.Args["subject"]), text(call.Args["body"])
	}
	class := ""
	if ev := call.Event; ev != nil {
		class = ev.Class
		m.tag = ev.Class + ":" + ev.DocID
		if link := db.DocumentLink(ev.Class); link != nil {
			m.link = link(ev.DocID)
		} else if within := db.DocumentWithin(ev.Class); within != nil {
			m.within = within(ev.DocID)
		}
	}

	// Who is told: the people named, the members of the groups named,
	// and whoever acts for each of them now (item 7). Nobody passes on
	// what was passed to them.
	var list []*receiver
	by := map[string]*receiver{}
	add := func(id string) *receiver {
		r := by[id]
		if r == nil {
			r = &receiver{id: id}
			by[id] = r
			list = append(list, r)
		}
		return r
	}
	for _, id := range names(call.Args["users"]) {
		add(id).named = true
	}
	for _, g := range names(call.Args["groups"]) {
		for _, id := range db.MembersOf(g) {
			add(id).named = true
		}
	}
	people := map[string]*fado.Reach{}
	var missed []string
	miss := func(id, why string) { missed = append(missed, id+": "+why) }
	for _, r := range append([]*receiver(nil), list...) {
		reach, err := db.ReachOf(ctx, r.id)
		if err != nil {
			return nil, err
		}
		if reach == nil {
			miss(r.id, "no such user")
			continue
		}
		people[r.id] = reach
		if reach.User.Disabled || reach.User.Kind != fado.ActorPerson {
			continue
		}
		deputies, err := db.ActingFor(ctx, r.id, class)
		if err != nil {
			return nil, err
		}
		for _, d := range deputies {
			who := reach.User.Name
			if who == "" {
				who = reach.User.ID
			}
			dr := add(d)
			dr.acts = append(dr.acts, who)
		}
	}

	told, err := db.Told(ctx, call.Key)
	if err != nil {
		return nil, err
	}
	// reached says the person was reached by this action already, at an
	// earlier attempt; elsewhere says a neighbour of the same commit
	// reached them on the channel.
	reached := map[string]bool{}
	elsewhere := map[string]bool{}
	for _, t := range told {
		if t.Call == call.Key {
			reached[t.User] = true
		} else {
			elsewhere[t.User+"\x00"+t.Channel] = true
		}
	}

	later := false
	var down *broken
	for _, r := range list {
		reach := people[r.id]
		if reach == nil {
			if !r.named {
				// One who acts for somebody: read now.
				if reach, err = db.ReachOf(ctx, r.id); err != nil {
					return nil, err
				}
			}
			if reach == nil {
				continue
			}
		}
		u := reach.User
		if u.Disabled || reached[u.ID] {
			continue
		}
		if u.Kind != fado.ActorPerson {
			miss(u.ID, "not a person")
			continue
		}
		// The channel of the action, or when the person turned it off the
		// first one they keep on and can be reached on (item 9).
		on, moved := channel, false
		if quiet(u, channel) {
			on, moved = "", true
			for _, c := range order {
				if n.sends(c) && !quiet(u, c) && n.chans[c].has(reach) {
					on = c
					break
				}
			}
			if on == "" {
				miss(u.ID, "turned "+channel+" off, and is reached no other way")
				continue
			}
			if elsewhere[u.ID+"\x00"+on] {
				// The same rule told them there already.
				continue
			}
		}
		if !moved && elsewhere[u.ID+"\x00"+on] {
			// A neighbour's message came to this channel in place of its
			// own, which the person turned off: one message, not two.
			continue
		}
		if !n.chans[on].has(reach) {
			miss(u.ID, n.lacks(on))
			continue
		}
		phones, err := n.chans[on].send(ctx, db, reach, withFor(m, r))
		switch {
		case err == nil:
			if err := db.MarkTold(ctx, call.Key, u.ID, on, phones); err != nil {
				return nil, err
			}
			reached[u.ID] = true
		case errors.Is(err, errLater):
			later = true
		case errors.As(err, &down):
			// The channel sends nothing for anybody: the action fails,
			// and is tried again once the server is put right.
			return nil, down.err
		default:
			miss(u.ID, err.Error())
		}
	}
	if later {
		// Asked again, the people reached are not sent the message twice.
		return nil, errors.New("a channel did not take the message for everybody; the rest is sent at the next attempt")
	}
	sort.Strings(missed)
	return fado.Values{"sent": len(reached), "missed": strings.Join(missed, "; ")}, nil
}

// quiet reports whether a person turned a channel off for themselves.
func quiet(u *fado.User, channel string) bool {
	for _, c := range u.Quiet {
		if c == channel {
			return true
		}
	}
	return false
}

// lacks says why a person cannot be reached on a channel.
func (n *Notifier) lacks(channel string) string {
	if channel == Push {
		return "no phone"
	}
	return "no address"
}

// withFor is the message as one receiver gets it: one who is told for
// somebody else reads for whom (item 7).
func withFor(m message, r *receiver) message {
	if len(r.acts) == 0 {
		return m
	}
	who := strings.Join(r.acts, ", ")
	m.also = "For " + who + "."
	if r.named {
		m.also = "Also for " + who + "."
	}
	return m
}

// said is the text of a message with for whom it is, on the line under
// it: what a phone shows.
func (m message) said() string {
	switch {
	case m.also == "":
		return m.text
	case m.text == "":
		return m.also
	}
	return m.text + "\n" + m.also
}

// pushes is the channel of the phones.
type pushes struct{ n *Notifier }

func (p pushes) has(r *fado.Reach) bool { return len(r.Phones) > 0 }

// send sends a message to every phone of a person. The person is
// reached when one phone took it.
func (p pushes) send(ctx context.Context, db *fado.DB, r *fado.Reach, m message) ([]string, error) {
	n := p.n
	s, err := n.signing(ctx, db)
	if err != nil {
		return nil, err
	}
	// What the people's page on the phone shows: a title, a text, and
	// where a tap leads.
	opens := m.link
	if opens == "" {
		opens = m.within
	}
	payload, err := json.Marshal(map[string]string{"title": cut(m.title, 200), "body": cut(m.said(), 1500), "url": opens, "tag": cut(m.tag, 200)})
	if err != nil {
		return nil, err
	}
	var took []string
	var last error
	for i := range r.Phones {
		phone := &r.Phones[i]
		switch err := n.push(ctx, s, phone, payload); {
		case err == nil:
			took = append(took, phone.ID)
		case errors.Is(err, errGone):
			if err := db.ForgetPhone(ctx, phone.ID); err != nil {
				return nil, err
			}
			if last == nil {
				last = errors.New("no phone")
			}
		default:
			if last == nil || errors.Is(err, errLater) {
				last = err
			}
		}
	}
	if len(took) > 0 {
		return took, nil
	}
	return nil, last
}

// signing is the signer of the database's pushes, read once.
func (n *Notifier) signing(ctx context.Context, db *fado.DB) (*signer, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.signer != nil {
		return n.signer, nil
	}
	raw, err := db.PushSigningKey(ctx)
	if err != nil {
		return nil, err
	}
	s, err := newSigner(raw)
	if err != nil {
		return nil, err
	}
	n.signer = s
	return s, nil
}

// PublicKey is the public key of the database's pushes, as a phone's
// browser is given it when the person allows messages: 65 bytes in the
// URL alphabet of base64.
func (n *Notifier) PublicKey(ctx context.Context) (string, error) {
	db := n.db.Load()
	if db == nil {
		return "", errors.New("the database is not open yet")
	}
	s, err := n.signing(ctx, db)
	if err != nil {
		return "", err
	}
	return s.public, nil
}

// limitRounds is how often the news of a limit is sent to those a channel
// did not take it for, and limitWait how long is waited before each.
const limitRounds = 5

var limitWait = time.Minute

// Limit tells the administrators that a month has used most of what the
// limit of a connection gives, or all of it: the function to give
// fado.Open under Options.LimitNews (ADR-0147, item 6). Each person is
// told once, on the first channel they keep on and can be reached on. It
// answers at once and sends in the background.
func (n *Notifier) Limit(news fado.LimitNews) {
	go n.limit(context.Background(), news)
}

func (n *Notifier) limit(ctx context.Context, news fado.LimitNews) {
	db := n.db.Load()
	if db == nil {
		return
	}
	m := limitMessage(news)
	waiting := db.MembersOf(fado.GroupAdministrators)
	for round := 0; round < limitRounds && len(waiting) > 0; round++ {
		if round > 0 {
			time.Sleep(limitWait)
		}
		var later []string
		for _, id := range waiting {
			reach, err := db.ReachOf(ctx, id)
			if err != nil {
				later = append(later, id)
				continue
			}
			if reach == nil || reach.User.Disabled || reach.User.Kind != fado.ActorPerson {
				continue
			}
			for _, c := range order {
				if !n.sends(c) || quiet(reach.User, c) || !n.chans[c].has(reach) {
					continue
				}
				_, err := n.chans[c].send(ctx, db, reach, m)
				if err == nil {
					break
				}
				if errors.Is(err, errLater) {
					later = append(later, id)
					break
				}
				// Refused here: the next channel they keep on may take it.
			}
		}
		waiting = later
	}
}

// limitMessage says the news in words. It gives the part of the limit
// that is used and no figure of it: a message is read on a locked phone.
func limitMessage(news fado.LimitNews) message {
	names, verb, them := strings.Join(news.Connections, ", "), " has", "it"
	if last := len(news.Connections) - 1; last > 0 {
		names, verb = strings.Join(news.Connections[:last], ", ")+" and "+news.Connections[last], " have"
		them = "them"
	}
	m := message{tag: "limit:" + strings.Join(news.Connections, ",")}
	if news.Reached {
		m.title = names + verb + " reached the limit of this month"
		m.text = "Nothing more is sent over " + them + " until an administrator raises the limit or the next month begins. What was asked waits."
		return m
	}
	m.title = names + verb + " used " + strconv.Itoa(int(news.Used*100)) + "% of the limit of this month"
	m.text = "At the limit nothing more is sent over " + them + " until an administrator raises the limit or the next month begins."
	return m
}
