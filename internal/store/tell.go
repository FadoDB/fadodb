package store

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/FadoDB/fadodb/internal/model"
)

// Telling people what waits for them (ADR-0118). The six actions are the
// engine's by their definitions (model/tell.go) and the host program's to
// carry out. What the database keeps for them is here: where a person is
// reached beside their e-mail, which channels they turned off, the phones
// they added, who acts for whom at this moment, who was told already by a
// queued action, and the key the pushes of this database are signed with.
// A database keeps all of it only when it keeps its users.

// tellDDL makes the tables of it, beside the users'.
var tellDDL = []string{
	`CREATE TABLE IF NOT EXISTS fado_user_reach (user TEXT PRIMARY KEY, mobile TEXT NOT NULL, slack TEXT NOT NULL, teams TEXT NOT NULL, google_chat TEXT NOT NULL, quiet TEXT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS fado_phones (id TEXT PRIMARY KEY, user TEXT NOT NULL, label TEXT NOT NULL, endpoint TEXT NOT NULL, p256dh TEXT NOT NULL, auth TEXT NOT NULL, added_at INTEGER NOT NULL, reached_at INTEGER NOT NULL)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS fado_phones_endpoint ON fado_phones (endpoint)`,
	`CREATE INDEX IF NOT EXISTS fado_phones_user ON fado_phones (user, added_at)`,
	`CREATE TABLE IF NOT EXISTS fado_told (event TEXT NOT NULL, call_key TEXT NOT NULL, user TEXT NOT NULL, channel TEXT NOT NULL, at INTEGER NOT NULL, PRIMARY KEY (call_key, user, channel))`,
	`CREATE INDEX IF NOT EXISTS fado_told_event ON fado_told (event)`,
	`CREATE TABLE IF NOT EXISTS fado_push_key (id INTEGER PRIMARY KEY, secret TEXT NOT NULL, made_at INTEGER NOT NULL)`,
}

// Phone is a phone a person added: the people's page on its home screen,
// with messages allowed (ADR-0118, item 8). A list never holds what the
// server sends to it with.
type Phone struct {
	ID   string `json:"id"`
	User string `json:"user"`
	// Label says which phone it is: "Ann's iPhone".
	Label string `json:"label,omitempty"`
	// Service is the host of the push service the phone named.
	Service string `json:"service"`
	AddedAt int64  `json:"added_at"`
	// ReachedAt is when a message last went out to it; 0 for never.
	ReachedAt int64 `json:"reached_at,omitempty"`
}

// PhoneSubscription is what a phone gives the page that asks to send it
// messages, as the browser writes it: the address of its push service
// and the two keys a message is encrypted for it with.
type PhoneSubscription struct {
	Endpoint string `json:"endpoint"`
	P256dh   string `json:"p256dh"`
	Auth     string `json:"auth"`
}

// PhoneToReach is a phone with what the server sends to it with. It is
// for the program that sends (package fado/notify), never for a list.
type PhoneToReach struct {
	Phone
	PhoneSubscription
}

// The kinds of change to a person's phones and channels, among the
// changes to a user.
const (
	PhoneAdded      = "phone_added"
	PhoneRemoved    = "phone_removed"
	ChannelsChanged = "channels_changed"
)

// The most phones one person keeps, and the longest label and address.
const (
	MaxPhones     = 10
	maxPhoneLabel = 100
	maxEndpoint   = 2048
	maxReachID    = 200
)

// CodeUnknownPhone: the database has no phone of that id, or it is
// another person's and the caller is no administrator.
const CodeUnknownPhone = "unknown_phone"

// defaultPushServices are the push services a phone may name: Google's,
// Mozilla's, Apple's and Microsoft's. A message is sent to no other
// host, whatever a browser says.
var defaultPushServices = []string{"fcm.googleapis.com", ".push.services.mozilla.com", ".push.apple.com", ".notify.windows.com"}

// pushService is one entry of the push services, written as an entry of
// package fado/outbound is: a host, a host and its port, a dot and a
// suffix, or with http:// a host reached in the clear.
type pushService struct {
	scheme, host, port string
	suffix             bool
}

func readPushServices(list []string) ([]pushService, *Error) {
	if list == nil {
		list = defaultPushServices
	}
	out := make([]pushService, 0, len(list))
	for _, text := range list {
		e := pushService{scheme: "https"}
		rest := text
		if strings.HasPrefix(rest, "http://") {
			e.scheme, rest = "http", rest[len("http://"):]
		}
		if strings.HasPrefix(rest, ".") {
			e.suffix = true
		}
		if at := strings.LastIndexByte(rest, ':'); at >= 0 {
			e.port, rest = rest[at+1:], rest[:at]
		}
		e.host = strings.ToLower(rest)
		if e.host == "" || e.host == "." || strings.ContainsAny(e.host, "/@ ") {
			return nil, hintf(CodeBadValue, "", "Options.PushServices: "+strconv.Quote(text)+" is no host", `write one as "fcm.googleapis.com", ".push.apple.com" for every host under it, or "http://127.0.0.1:9000"`)
		}
		out = append(out, e)
	}
	return out, nil
}

// pushServiceOf answers the host of an address a phone gave, when it is
// one of the push services.
func (s *Store) pushServiceOf(endpoint string) (string, bool) {
	u, err := url.Parse(endpoint)
	if err != nil || u.User != nil || u.Hostname() == "" || len(endpoint) > maxEndpoint {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	for _, e := range s.pushServices {
		if u.Scheme != e.scheme || (e.port != "" || u.Port() != "") && u.Port() != e.port {
			continue
		}
		if e.suffix && strings.HasSuffix(host, e.host) && len(host) > len(e.host) || !e.suffix && host == e.host {
			return host, true
		}
	}
	return "", false
}

// loadReach reads where each user is reached into the users just read.
func (s *Store) loadReach(ctx context.Context, users map[string]*User) error {
	rows, err := s.writer.QueryContext(ctx, "SELECT user, mobile, slack, teams, google_chat, quiet FROM fado_user_reach")
	if err != nil {
		return storageErr("read where the users are reached", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, mobile, slack, teams, chat, quiet string
		if err := rows.Scan(&id, &mobile, &slack, &teams, &chat, &quiet); err != nil {
			return storageErr("read where a user is reached", err)
		}
		u := users[id]
		if u == nil {
			continue
		}
		u.Mobile, u.Slack, u.Teams, u.GoogleChat = mobile, slack, teams, chat
		if json.Unmarshal([]byte(quiet), &u.Quiet) != nil {
			return &Error{Code: CodeStorage, Message: "the channels of the user " + strconv.Quote(id) + " cannot be read"}
		}
	}
	return rows.Err()
}

// writeReach keeps where a user is reached.
func writeReach(ctx context.Context, be backend, w execer, u *User) error {
	if u.Mobile == "" && u.Slack == "" && u.Teams == "" && u.GoogleChat == "" && len(u.Quiet) == 0 {
		if _, err := w.ExecContext(ctx, "DELETE FROM fado_user_reach WHERE user = ?", u.ID); err != nil {
			return storageErr("store where the user is reached", err)
		}
		return nil
	}
	quiet := u.Quiet
	if quiet == nil {
		quiet = []string{}
	}
	if _, err := w.ExecContext(ctx, be.replaceInto("fado_user_reach", []string{"user"}, "user", "mobile", "slack", "teams", "google_chat", "quiet"),
		u.ID, u.Mobile, u.Slack, u.Teams, u.GoogleChat, listJSON(quiet)); err != nil {
		return storageErr("store where the user is reached", err)
	}
	return nil
}

// sameReach reports whether two users are reached at the same places.
func sameReach(a, b *User) bool {
	return a.Mobile == b.Mobile && a.Slack == b.Slack && a.Teams == b.Teams && a.GoogleChat == b.GoogleChat && strings.Join(a.Quiet, ",") == strings.Join(b.Quiet, ",")
}

// checkReach reads the four addresses a user is given beside the e-mail
// (ADR-0118, item 6): a mobile number with its country, and the person's
// ids in the company's Slack, Teams and Google Chat. Each may be empty.
func checkReach(u *User) *Error {
	if u.Mobile == "" && u.Slack == "" && u.Teams == "" && u.GoogleChat == "" {
		return nil
	}
	if u.Kind != ActorPerson {
		return &Error{Code: CodeBadValue, Path: "/mobile", Message: "a person is told what waits for them, and this user is " + article(u.Kind),
			Hint: "an agent and a service are told by the stream of changes; leave mobile, slack, teams and google_chat out"}
	}
	if u.Mobile != "" {
		u.Mobile = strings.Map(func(r rune) rune {
			if r == ' ' || r == '-' || r == '(' || r == ')' {
				return -1
			}
			return r
		}, u.Mobile)
		digits := strings.TrimPrefix(u.Mobile, "+")
		if !strings.HasPrefix(u.Mobile, "+") || len(digits) < 8 || len(digits) > 15 || strings.IndexFunc(digits, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
			return &Error{Code: CodeBadValue, Path: "/mobile", Message: strconv.Quote(u.Mobile) + " is not a mobile number with its country",
				Hint: "write it as +48601200300: a plus, the country, the number, 8 to 15 digits"}
		}
	}
	for _, id := range []struct{ name, value string }{{"slack", u.Slack}, {"teams", u.Teams}, {"google_chat", u.GoogleChat}} {
		if len(id.value) > maxReachID || strings.IndexFunc(id.value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
			return &Error{Code: CodeBadValue, Path: "/" + id.name, Message: id.name + " is the person's id there, a text of at most " + strconv.Itoa(maxReachID) + " characters without a space",
				Hint: "leave it out when the person has the same e-mail there: the server finds them by it"}
		}
	}
	return nil
}

// shownTo is a user as a caller reads it (ADR-0118, item 6): where a
// person is reached beside the e-mail, and what they turned off, are for
// the person and for a database administrator.
func shownTo(u *User, p Principal) *User {
	if u.Mobile == "" && u.Slack == "" && u.Teams == "" && u.GoogleChat == "" && len(u.Quiet) == 0 {
		return u
	}
	if p.ID == u.ID || p.in(GroupAdministrators) {
		return u
	}
	shown := *u
	shown.Mobile, shown.Slack, shown.Teams, shown.GoogleChat, shown.Quiet = "", "", "", "", nil
	return &shown
}

// tells reports whether an action is one of the six that tell people.
func tells(action string) bool {
	_, ok := model.TellChannel(action)
	return ok
}

// SetUp reports whether this process sends on a channel: the host
// program gave the function of its action.
func (s *Store) setUp(channel string) bool {
	a := s.actionNamed(model.TellAction(channel))
	return a != nil && a.fn != nil
}

// reachable are the channels a person can be told on now: the ones this
// process sends on and the person has an address for. Slack, Teams and
// Google Chat find a person by the e-mail when the id is not given.
func (s *Store) reachable(ctx context.Context, u *User) ([]string, error) {
	var out []string
	for _, c := range model.Channels() {
		if !s.setUp(c) {
			continue
		}
		has := false
		switch c {
		case model.ChannelMail:
			has = u.Email != ""
		case model.ChannelSMS:
			has = u.Mobile != ""
		case model.ChannelSlack:
			has = u.Slack != "" || u.Email != ""
		case model.ChannelTeams:
			has = u.Teams != "" || u.Email != ""
		case model.ChannelChat:
			has = u.GoogleChat != "" || u.Email != ""
		case model.ChannelPush:
			var n int
			if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM fado_phones WHERE user = ?", u.ID).Scan(&n); err != nil {
				return nil, storageErr("count the phones", err)
			}
			has = n > 0
		}
		if has {
			out = append(out, c)
		}
	}
	return out, nil
}

// ownRecord is the check of a call a person makes about their own record:
// the database keeps users, and the caller is one of them, a person.
func (s *Store) ownRecord(ctx context.Context, opts []Option, what string) (options, *User, *Error) {
	o, e := s.known(ctx, opts, what)
	if e != nil {
		return o, nil, e
	}
	if e := refuseAt(o, "change to a user"); e != nil {
		return o, nil, e
	}
	s.people.mu.RLock()
	u := s.people.users[o.principal.ID]
	s.people.mu.RUnlock()
	if u == nil || u.Kind != ActorPerson || o.principal.For != "" {
		return o, nil, hintf(CodeForbidden, "", who(o.principal)+" may not "+what, "this is a person's own, about their own record: nobody does it for them, an agent they connected neither")
	}
	return o, u, nil
}

// SetChannels says which channels the caller turned off for themselves
// (ADR-0118, item 9), the whole list each time; an empty one turns every
// channel on again. What a designer hung on a state's door is what every
// person gets unless they turned it off, and one way to reach them
// always stays: a list that leaves none is refused.
func (s *Store) SetChannels(ctx context.Context, quiet []string, opts ...Option) (*User, error) {
	o, u, e := s.ownRecord(ctx, opts, "choose their channels")
	if e != nil {
		return nil, e
	}
	off := map[string]bool{}
	for _, c := range quiet {
		known := false
		for _, name := range model.Channels() {
			known = known || name == c
		}
		if !known {
			e := hintf(CodeBadValue, "", strconv.Quote(c)+" is no channel", "the channels are "+strings.Join(model.Channels(), ", "))
			e.Path = "/quiet"
			return nil, e
		}
		off[c] = true
	}
	can, err := s.reachable(ctx, u)
	if err != nil {
		return nil, err
	}
	left := 0
	for _, c := range can {
		if !off[c] {
			left++
		}
	}
	if len(off) == len(model.Channels()) || len(can) > 0 && left == 0 {
		e := hintf(CodeBadValue, "", "the list would leave no way to reach "+strconv.Quote(u.ID), "keep one way to reach you: leave one of "+strings.Join(can, ", ")+" out of the list")
		if len(can) == 0 {
			e.Hint = "keep one way to reach you: leave a channel out of the list"
		}
		e.Path = "/quiet"
		return nil, e
	}
	changed := *u
	changed.Quiet = nil
	for _, c := range model.Channels() {
		if off[c] {
			changed.Quiet = append(changed.Quiet, c)
		}
	}
	err = s.writeUsers(ctx, func(w execer, now int64) error {
		if err := writeReach(ctx, s.be, w, &changed); err != nil {
			return err
		}
		return recordUserChange(ctx, w, u.ID, ChannelsChanged, o.principal, now, &changed)
	}, func() {
		// The user as it is now, which another change may have replaced.
		now := *s.people.users[u.ID]
		now.Quiet = changed.Quiet
		changed = now
		s.people.users[u.ID] = &changed
	})
	if err != nil {
		return nil, err
	}
	return &changed, nil
}

// rawKey reads a key of a subscription, as browsers write it: base64 of
// the URL alphabet, with or without its padding.
func rawKey(text string) ([]byte, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(text, "="))
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(text, "="))
	}
	return raw, err == nil
}

// AddPhone keeps a phone of the caller (ADR-0118, item 8): what the
// phone gave the people's page when the person allowed messages. The
// address is one of a push service, and nothing else is ever sent to.
// The same phone added again is the same phone, with what it gives now;
// a phone another person added before is this person's from now on,
// since one browser holds one subscription.
func (s *Store) AddPhone(ctx context.Context, sub PhoneSubscription, label string, opts ...Option) (*Phone, error) {
	o, u, e := s.ownRecord(ctx, opts, "add a phone")
	if e != nil {
		return nil, e
	}
	service, ok := s.pushServiceOf(sub.Endpoint)
	if !ok {
		e := hintf(CodeBadValue, "", "the address of the phone is not one of a push service", "a phone is added by the people's page on it, which hands on what the phone's browser gives; messages go to the push services of Google, Mozilla, Apple and Microsoft only")
		e.Path = "/subscription/endpoint"
		return nil, e
	}
	point, okPoint := rawKey(sub.P256dh)
	secret, okSecret := rawKey(sub.Auth)
	if okPoint {
		_, err := ecdh.P256().NewPublicKey(point)
		okPoint = err == nil
	}
	if !okPoint || !okSecret || len(secret) != 16 {
		e := hintf(CodeBadValue, "", "the keys of the phone do not read", "p256dh is the phone's public key and auth its secret of 16 bytes, both as the browser writes them")
		e.Path = "/subscription"
		return nil, e
	}
	if len(label) > maxPhoneLabel || controlIn(label) >= 0 {
		e := hintf(CodeBadValue, "", "the label of a phone is a text of at most "+strconv.Itoa(maxPhoneLabel)+" characters on one line", `such as "Ann's iPhone"`)
		e.Path = "/label"
		return nil, e
	}
	p256dh, auth := base64.RawURLEncoding.EncodeToString(point), base64.RawURLEncoding.EncodeToString(secret)
	var random [7]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, &Error{Code: CodeStorage, Message: "make the id of a phone: " + err.Error()}
	}
	phone := &Phone{ID: keyText.EncodeToString(random[:])[:keyIDLen], User: u.ID, Label: label, Service: service}
	err := s.writeUsers(ctx, func(w execer, now int64) error {
		var had, whose string
		err := s.writer.QueryRowContext(ctx, "SELECT id, user FROM fado_phones WHERE endpoint = ?", sub.Endpoint).Scan(&had, &whose)
		switch {
		case err == nil:
			phone.ID = had
			if _, err := w.ExecContext(ctx, "UPDATE fado_phones SET user = ?, label = ?, p256dh = ?, auth = ? WHERE id = ?", u.ID, label, p256dh, auth, had); err != nil {
				return storageErr("store the phone", err)
			}
			if err := s.writer.QueryRowContext(ctx, "SELECT added_at, reached_at FROM fado_phones WHERE id = ?", had).Scan(&phone.AddedAt, &phone.ReachedAt); err != nil {
				return storageErr("read the phone", err)
			}
			if whose == u.ID {
				return nil
			}
		case err != sql.ErrNoRows:
			return storageErr("read the phones", err)
		default:
			var n int
			if err := s.writer.QueryRowContext(ctx, "SELECT count(*) FROM fado_phones WHERE user = ?", u.ID).Scan(&n); err != nil {
				return storageErr("count the phones", err)
			}
			if n >= MaxPhones {
				return hintf(CodeNotAllowed, "", strconv.Quote(u.ID)+" has "+strconv.Itoa(MaxPhones)+" phones, the most a person keeps", "remove one with remove_phone, as list_phones shows them")
			}
			phone.AddedAt = now
			if _, err := w.ExecContext(ctx, "INSERT INTO fado_phones (id, user, label, endpoint, p256dh, auth, added_at, reached_at) VALUES (?, ?, ?, ?, ?, ?, ?, 0)",
				phone.ID, u.ID, label, sub.Endpoint, p256dh, auth, now); err != nil {
				return storageErr("store the phone", err)
			}
		}
		return recordUserChange(ctx, w, u.ID, PhoneAdded, o.principal, now, phone)
	}, func() {})
	if err != nil {
		return nil, err
	}
	return phone, nil
}

// Phones lists the phones of a user, oldest first, never what the
// server sends to them with. A database administrator may ask of any
// user, and a user of itself.
func (s *Store) Phones(ctx context.Context, user string, opts ...Option) ([]*Phone, error) {
	o, e := s.known(ctx, opts, "list phones")
	if e != nil {
		return nil, e
	}
	if user == "" {
		user = o.principal.ID
	}
	if !o.principal.in(GroupAdministrators) && o.principal.ID != user {
		e := hintf(CodeForbidden, "", who(o.principal)+" may not list the phones of "+strconv.Quote(user),
			"a user lists its own; the phones of another are for the members of the system group "+GroupAdministrators)
		e.Path = "/system/" + GroupAdministrators
		return nil, e
	}
	s.people.mu.RLock()
	_, exists := s.people.users[user]
	s.people.mu.RUnlock()
	if !exists {
		e := unknownUser(user)
		e.Path = "/user"
		return nil, e
	}
	found, err := s.phonesOf(ctx, user)
	if err != nil {
		return nil, err
	}
	out := make([]*Phone, len(found))
	for i := range found {
		out[i] = &found[i].Phone
	}
	return out, nil
}

// phonesOf reads the phones of a user with what they are reached with.
func (s *Store) phonesOf(ctx context.Context, user string) ([]PhoneToReach, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, user, label, endpoint, p256dh, auth, added_at, reached_at FROM fado_phones WHERE user = ? ORDER BY added_at, id", user)
	if err != nil {
		return nil, storageErr("read the phones", err)
	}
	defer rows.Close()
	var out []PhoneToReach
	for rows.Next() {
		var p PhoneToReach
		if err := rows.Scan(&p.ID, &p.User, &p.Label, &p.Endpoint, &p.P256dh, &p.Auth, &p.AddedAt, &p.ReachedAt); err != nil {
			return nil, storageErr("read a phone", err)
		}
		if u, err := url.Parse(p.Endpoint); err == nil {
			p.Service = strings.ToLower(u.Hostname())
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// RemovePhone forgets a phone by its id: nothing is sent to it any more.
// A person removes their own, and a database administrator anybody's.
func (s *Store) RemovePhone(ctx context.Context, id string, opts ...Option) error {
	o, e := s.known(ctx, opts, "remove a phone")
	if e != nil {
		return e
	}
	if e := refuseAt(o, "change to a user"); e != nil {
		return e
	}
	phone := &Phone{ID: id}
	var endpoint string
	err := s.db.QueryRowContext(ctx, "SELECT user, label, endpoint, added_at, reached_at FROM fado_phones WHERE id = ?", id).Scan(&phone.User, &phone.Label, &endpoint, &phone.AddedAt, &phone.ReachedAt)
	if err != nil && err != sql.ErrNoRows {
		return storageErr("read the phone", err)
	}
	if err == sql.ErrNoRows || (!o.principal.in(GroupAdministrators) && phone.User != o.principal.ID) {
		return &Error{Code: CodeUnknownPhone, Path: "/phone", Message: "the database has no phone " + strconv.Quote(id), Hint: "a phone is named by its id, as list_phones shows it"}
	}
	if u, err := url.Parse(endpoint); err == nil {
		phone.Service = strings.ToLower(u.Hostname())
	}
	return s.writeUsers(ctx, func(w execer, now int64) error {
		if _, err := w.ExecContext(ctx, "DELETE FROM fado_phones WHERE id = ?", id); err != nil {
			return storageErr("remove the phone", err)
		}
		return recordUserChange(ctx, w, phone.User, PhoneRemoved, o.principal, now, phone)
	}, func() {})
}

// What follows is for the program that carries the six actions out
// (package fado/notify), which is the host program's own code: none of
// it is a command, and none asks who calls.

// Reach is one person as a message finds them: the user, their phones,
// and for whom they are told when they act for somebody.
type Reach struct {
	User   *User
	Phones []PhoneToReach
}

// ReachOf answers a user with where they are reached, and their phones.
// It answers nil for an id the database does not know.
func (s *Store) ReachOf(ctx context.Context, id string) (*Reach, error) {
	if !s.people.on {
		return nil, notKept()
	}
	s.people.mu.RLock()
	u := s.people.users[id]
	s.people.mu.RUnlock()
	if u == nil {
		return nil, nil
	}
	phones, err := s.phonesOf(ctx, id)
	if err != nil {
		return nil, err
	}
	return &Reach{User: u, Phones: phones}, nil
}

// MembersOf answers the ids of the users in a group, of either kind, in
// their order.
func (s *Store) MembersOf(group string) []string {
	s.people.mu.RLock()
	defer s.people.mu.RUnlock()
	var out []string
	for id, u := range s.people.users {
		if member(u, group) {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// ActingFor answers who acts for a person on a class at this moment
// (ADR-0053; ADR-0118, item 7): the people who hold a substitution for
// them that stands now and covers the class, in the order of their ids.
// An agent a person connected acts for them too, and is no person: it is
// left out.
func (s *Store) ActingFor(ctx context.Context, person, class string) ([]string, error) {
	if !s.people.on {
		return nil, notKept()
	}
	given, e := s.grantsWhere(ctx, `"for" = ?`, person)
	if e != nil {
		return nil, e
	}
	now := s.now().Unix()
	seen := map[string]bool{}
	var out []string
	s.people.mu.RLock()
	defer s.people.mu.RUnlock()
	for i := range given {
		g := &given[i]
		if u := s.people.users[g.by]; u == nil || u.Kind != ActorPerson || u.Disabled || seen[g.by] || !g.covers(class, now, now) {
			continue
		}
		seen[g.by] = true
		out = append(out, g.by)
	}
	sort.Strings(out)
	return out, nil
}

// ToldRow says that a queued action reached a person on a channel.
type ToldRow struct {
	// Call is the key of the action that reached them.
	Call    string
	User    string
	Channel string
}

// eventOf is the event of a queued action by its key, "<event>:<idx>";
// the key of a trial is its own event.
func eventOf(call string) string {
	if at := strings.LastIndexByte(call, ':'); at > 0 && !strings.HasPrefix(call, "try:") {
		return call[:at]
	}
	return call
}

// Told answers whom the actions of one commit reached already, by the
// key of one of them (ADR-0118, item 11): an action that is tried again
// sends nobody the same message twice, and a message that goes to a
// person on another channel than its own, because they turned its own
// off, is not sent when a neighbour of the same rule reached them there
// (item 9).
func (s *Store) Told(ctx context.Context, call string) ([]ToldRow, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT call_key, user, channel FROM fado_told WHERE event = ? ORDER BY at, call_key, user", eventOf(call))
	if err != nil {
		return nil, storageErr("read who was told", err)
	}
	defer rows.Close()
	var out []ToldRow
	for rows.Next() {
		var r ToldRow
		if err := rows.Scan(&r.Call, &r.User, &r.Channel); err != nil {
			return nil, storageErr("read who was told", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// MarkTold writes that a queued action reached a person on a channel,
// and when phones took the message, that they did.
func (s *Store) MarkTold(ctx context.Context, call, user, channel string, phones []string) error {
	return s.writeUsers(ctx, func(w execer, now int64) error {
		if _, err := w.ExecContext(ctx, s.be.replaceInto("fado_told", []string{"call_key", "user", "channel"}, "call_key", "user", "channel", "event", "at"), call, user, channel, eventOf(call), now); err != nil {
			return storageErr("write who was told", err)
		}
		for _, id := range phones {
			if _, err := w.ExecContext(ctx, "UPDATE fado_phones SET reached_at = ? WHERE id = ?", now, id); err != nil {
				return storageErr("write that the phone was reached", err)
			}
		}
		return nil
	}, func() {})
}

// ForgetPhone forgets a phone whose push service answered that it is
// gone (ADR-0118, item 8): the person took the page off the phone, or
// took its leave to send back. The person's next sign-in there offers it
// again.
func (s *Store) ForgetPhone(ctx context.Context, id string) error {
	return s.writeUsers(ctx, func(w execer, now int64) error {
		var user string
		err := s.writer.QueryRowContext(ctx, "SELECT user FROM fado_phones WHERE id = ?", id).Scan(&user)
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return storageErr("read the phone", err)
		}
		if _, err := w.ExecContext(ctx, "DELETE FROM fado_phones WHERE id = ?", id); err != nil {
			return storageErr("forget the phone", err)
		}
		return recordUserChange(ctx, w, user, PhoneRemoved, engineActor, now, &Phone{ID: id, User: user})
	}, func() {})
}

// PushSigningKey answers the key the pushes of this database are signed with,
// a P-256 private key as 32 bytes, made the first time it is asked for
// (ADR-0118, item 8). It is kept in the database, beside the phones it
// is good for: a phone takes messages only from the key it was added
// under, so the two are restored, moved and lost together.
func (s *Store) PushSigningKey(ctx context.Context) ([]byte, error) {
	var text string
	err := s.db.QueryRowContext(ctx, "SELECT secret FROM fado_push_key WHERE id = 1").Scan(&text)
	if err == sql.ErrNoRows {
		key, kerr := ecdh.P256().GenerateKey(rand.Reader)
		if kerr != nil {
			return nil, &Error{Code: CodeStorage, Message: "make the key of the pushes: " + kerr.Error()}
		}
		made := base64.RawURLEncoding.EncodeToString(key.Bytes())
		err = s.writeUsers(ctx, func(w execer, now int64) error {
			// Two that ask at once: the first one's key stands.
			switch err := s.writer.QueryRowContext(ctx, "SELECT secret FROM fado_push_key WHERE id = 1").Scan(&text); err {
			case nil:
				return nil
			case sql.ErrNoRows:
			default:
				return storageErr("read the key of the pushes", err)
			}
			text = made
			if _, err := w.ExecContext(ctx, "INSERT INTO fado_push_key (id, secret, made_at) VALUES (1, ?, ?)", made, now); err != nil {
				return storageErr("store the key of the pushes", err)
			}
			return nil
		}, func() {})
	}
	if err != nil {
		if e, ok := err.(*Error); ok {
			return nil, e
		}
		return nil, storageErr("read the key of the pushes", err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(text)
	if err != nil || len(raw) != 32 {
		return nil, &Error{Code: CodeStorage, Message: "the key of the pushes cannot be read"}
	}
	return raw, nil
}

// PushKey answers the public half of the key the pushes are signed
// with, as a phone's browser is given it when a person allows messages:
// 65 bytes in the URL alphabet of base64. Every user may ask. A process
// that sends nothing to phones answers not_supported, so that a page
// offers no phone it could not reach.
func (s *Store) PushKey(ctx context.Context, opts ...Option) (string, error) {
	if _, e := s.known(ctx, opts, "read the key of the pushes"); e != nil {
		return "", e
	}
	if !s.setUp(model.ChannelPush) {
		return "", hintf(CodeNotSupported, "", "this server sends nothing to phones", "Send to the phone is carried out by the program that opened the database, as fadodb serve does unless its settings turn it off")
	}
	raw, err := s.PushSigningKey(ctx)
	if err != nil {
		return "", err
	}
	key, err := ecdh.P256().NewPrivateKey(raw)
	if err != nil {
		return "", &Error{Code: CodeStorage, Message: "the key of the pushes cannot be read"}
	}
	return base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()), nil
}
