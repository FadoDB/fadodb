package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Signing in (ADR-0071, ADR-0088): a person proves who they are with a
// passkey (passkeys.go, phone.go) or with the company's sign-on
// (signon.go), and with nothing else; the server gives them a session,
// kept as the hash of a secret, as a key is. Every sign-in, and every
// one refused, is kept.

// WayKey is, in the log of sign-ins, an agent or a service that signs
// in as itself, with one of its keys (ADR-0122); the log keeps the
// refused ones (ADR-0136). The ways of a person are WayPasskey, WayPhone
// and WaySignOn.
const WayKey = "key"

// What went with passwords and the second step (ADR-0088, item 11, step
// 4). Nothing writes these any more. A database made before holds them:
// in its log of sign-ins and among the changes of its users, which are
// read and shown as they are, and in its sessions, which hold no more.
const (
	wayPassword       = "password"
	waySecondStep     = "second_step"
	wayLink           = "link"
	passwordLinkMade  = "password_link_made"
	secondStepCleared = "second_step_cleared"
)

// SessionLengths are how long a session holds: unused, and at most.
type SessionLengths struct {
	Idle, Max time.Duration
}

// DefaultSessionLengths are the lengths of ADR-0071, item 5.
var DefaultSessionLengths = SessionLengths{Idle: 8 * time.Hour, Max: 30 * 24 * time.Hour}

// Session is a session as the database lists it. Token is the secret
// the browser holds, in the answer that makes the session and nowhere
// after.
type Session struct {
	ID        string `json:"id"`
	User      string `json:"user"`
	Way       string `json:"way"`
	Address   string `json:"address,omitempty"`
	CreatedAt int64  `json:"created_at"`
	UsedAt    int64  `json:"used_at"`
	Ends      int64  `json:"ends"`
	Idle      int64  `json:"idle"`
	EndedAt   int64  `json:"ended_at,omitempty"`
	EndedBy   string `json:"ended_by,omitempty"`
	// Passkey is the id of the passkey the session began with, for one
	// begun with a passkey (ADR-0088): removing it ends the session.
	Passkey string `json:"passkey,omitempty"`
	Token   string `json:"-"`
}

// SignInEntry is one sign-in as the log keeps it, refused or not.
type SignInEntry struct {
	Seq     int64  `json:"seq"`
	At      int64  `json:"at"`
	User    string `json:"user"`
	Way     string `json:"way"`
	Address string `json:"address,omitempty"`
	OK      bool   `json:"ok"`
	// Tries, when there is one, is how many sign-ins the entry counts:
	// those refused because the user or the address had to wait, one
	// entry for each wait, and the wrong keys of an agent or a service
	// that came again within a minute (ADR-0136, item 4). At is then the
	// moment of the last.
	Tries int64 `json:"tries,omitempty"`
}

// SignInFilter narrows the log of sign-ins: to one user, from a moment,
// after a seq, at most so many.
type SignInFilter struct {
	User  string
	Since int64
	After int64
	Limit int
}

// The secret of signing in: a session's token, fados_ and its id, as
// long as a key's (ADR-0057, item 3).
const (
	sessionPrefix = "fados_"
	// touchEvery is how often the moment a session was last used is
	// written: its idle end is worked out from memory, and a session
	// used a minute ago is not a write at every request.
	touchEvery = 5 * 60
)

// signinDDL makes the tables of signing in, beside the users' (ADR-0071,
// item 11). They are made on every open, so a database of the same
// engine schema gains them. The tables of passwords, of the links that
// set one and of the second steps are made no more (ADR-0088, item 11,
// step 4): a database made before keeps them, and nothing reads or
// writes them.
var signinDDL = []string{
	`CREATE TABLE IF NOT EXISTS fado_sessions (id TEXT PRIMARY KEY, user TEXT NOT NULL, hash BLOB NOT NULL, way TEXT NOT NULL, address TEXT NOT NULL, created_at INTEGER NOT NULL, used_at INTEGER NOT NULL, ends INTEGER NOT NULL, idle INTEGER NOT NULL, ended_at INTEGER NOT NULL, ended_by TEXT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS fado_sign_ins (seq INTEGER PRIMARY KEY AUTOINCREMENT, at INTEGER NOT NULL, user TEXT NOT NULL, way TEXT NOT NULL, address TEXT NOT NULL, ok INTEGER NOT NULL)`,
}

// triesDDL makes the table of how many tries an entry of the log of
// sign-ins counts, beside the log, so that a database made before opens
// as it is (ADR-0136, item 4).
var triesDDL = []string{
	`CREATE TABLE IF NOT EXISTS fado_sign_in_tries (seq INTEGER PRIMARY KEY, tries INTEGER NOT NULL)`,
}

// signing is what the store holds of signing in, under its own lock:
// the sessions, read when the database is opened; the count of recent
// failures by user and by address; and the key the challenges of
// passkeys are signed with, made when the database is opened, with the
// challenges used that have not ended (passkeys.go).
type signing struct {
	mu       sync.Mutex
	sessions map[string]*heldSession
	fails    map[string]*failures
	key      [32]byte
	used     map[string]int64
	// The codes for a phone that hold, each by what it is of (an
	// invitation or a person), and by the hashes of its two secrets.
	codes     map[string]*phoneCode
	links     map[[sha256.Size]byte]*phoneCode
	computers map[[sha256.Size]byte]*phoneCode
	// The tickets that open this database, a sandbox, for a person of its
	// server, by their hashes (sandboxfill.go).
	tickets map[[sha256.Size]byte]wayIn
}

type heldSession struct {
	Session
	hash    [sha256.Size]byte
	written int64
}

type failures struct {
	n    int
	last int64
}

// refused is the refusal of a sign-in, in the same words whatever was
// wrong.
func refused() *Error {
	return hintf(CodeSignInRefused, "", "the sign-in was not taken: what was given is not right, or is not one that holds",
		"try again, or ask an administrator of the database for an invitation")
}

func (s *Store) signingIn() *signing {
	s.sign.mu.Lock()
	if s.sign.fails == nil {
		s.sign.fails = map[string]*failures{}
		s.sign.used = map[string]int64{}
		s.sign.codes = map[string]*phoneCode{}
		s.sign.links = map[[sha256.Size]byte]*phoneCode{}
		s.sign.computers = map[[sha256.Size]byte]*phoneCode{}
		s.sign.tickets = map[[sha256.Size]byte]wayIn{}
		if _, err := rand.Read(s.sign.key[:]); err != nil {
			// The system's source of random bytes does not fail; if it
			// did, no challenge it signs would be let through.
			panic("store: no random bytes for the key of the challenges: " + err.Error())
		}
		if s.sign.sessions == nil {
			s.sign.sessions = map[string]*heldSession{}
		}
	}
	s.sign.mu.Unlock()
	return &s.sign
}

// loadSessions reads the sessions that may still hold. Open calls it for
// a database that keeps its users. A session that began with a password,
// in a database made before passwords went (ADR-0088, item 11, step 4),
// holds no more: it is not read, and the person signs in with a passkey.
func (s *Store) loadSessions(ctx context.Context) error {
	now := s.now().Unix()
	rows, err := s.writer.QueryContext(ctx, "SELECT s.id, s.user, s.hash, s.way, s.address, s.created_at, s.used_at, s.ends, s.idle, coalesce(p.passkey, '') FROM fado_sessions s LEFT JOIN fado_session_passkeys p ON p.session = s.id WHERE s.ended_at = 0 AND s.ends > ? AND s.way NOT IN (?, ?, ?)", now, wayPassword, waySecondStep, wayLink)
	if err != nil {
		return storageErr("read the sessions", err)
	}
	defer rows.Close()
	held := map[string]*heldSession{}
	for rows.Next() {
		h := &heldSession{}
		var hash []byte
		if err := rows.Scan(&h.ID, &h.User, &hash, &h.Way, &h.Address, &h.CreatedAt, &h.UsedAt, &h.Ends, &h.Idle, &h.Passkey); err != nil {
			return storageErr("read a session", err)
		}
		copy(h.hash[:], hash)
		h.written = h.UsedAt
		held[h.ID] = h
	}
	if err := rows.Err(); err != nil {
		return storageErr("read the sessions", err)
	}
	s.sign.mu.Lock()
	s.sign.sessions = held
	s.sign.mu.Unlock()
	return nil
}

// secretText makes the id and the secret of a token, in the alphabet of
// a key.
func secretText() (id, secret string, err error) {
	var random [7 + 32]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", "", err
	}
	return keyText.EncodeToString(random[:7])[:keyIDLen], keyText.EncodeToString(random[7:]), nil
}

// splitToken reads a token of a prefix into its id and the hash of its
// secret.
func splitToken(token, prefix string) (string, [sha256.Size]byte, bool) {
	if len(token) != len(prefix)+keyIDLen+1+secretLen || token[:len(prefix)] != prefix || token[len(prefix)+keyIDLen] != '_' {
		return "", [sha256.Size]byte{}, false
	}
	return token[len(prefix) : len(prefix)+keyIDLen], hashSecret(token[len(prefix)+keyIDLen+1:]), true
}

// waitFor says how long sign-ins for a user or from an address wait:
// after five failures for a user, or twenty from an address, which many
// people of one office share, within a quarter of an hour, one second,
// then twice as long after each failure, up to a quarter of an hour. It
// says too which of them has to wait the longest.
func (g *signing) waitFor(now int64, keys ...string) (int64, string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var wait int64
	var who string
	for _, k := range keys {
		f := g.fails[k]
		if f == nil || now-f.last > 15*60 {
			continue
		}
		free := 5
		if strings.HasPrefix(k, "a:") {
			free = 20
		}
		if f.n >= free {
			d := int64(1) << min(f.n-free, 10)
			if d > 15*60 {
				d = 15 * 60
			}
			// The moments are whole seconds, and a failure at second L
			// happened anywhere within it: the wait holds through the
			// second L+d, so that it is never shorter than d, nor
			// nothing when the clock turns a second between a failure
			// and the next try.
			if now <= f.last+d {
				if d := max(f.last+d-now, 1); d > wait {
					wait, who = d, k
				}
			}
		}
	}
	return wait, who
}

// mayTry refuses a sign-in while its user or its address has to wait.
// The refused tries of one wait are counted, and are one entry of the
// log when the wait is over (ADR-0136, item 4).
func (s *Store) mayTry(now int64, user, way, address string, keys ...string) error {
	wait, who := s.signingIn().waitFor(now, keys...)
	if wait == 0 {
		return nil
	}
	s.refusing.signIn(who, user, way, address, now, now+wait, true)
	return tooMany(wait)
}

// KeepWrongKey keeps in the log of sign-ins that an agent or a service
// of the database signed in as itself with a key that is not one of its
// own that holds (ADR-0136, item 4): the first at once, and those of the
// minute after it as one entry. An id that is no agent and no service
// leaves nothing.
func (s *Store) KeepWrongKey(ctx context.Context, id, address string) error {
	if !s.people.on {
		return nil
	}
	s.people.mu.RLock()
	u := s.people.users[id]
	s.people.mu.RUnlock()
	if u == nil || u.Kind != ActorAgent && u.Kind != ActorService {
		return nil
	}
	now := s.now().Unix()
	if !s.refusing.signIn("k:"+id, id, WayKey, address, now, now+refusalMinute, false) {
		return nil
	}
	return s.keepSignIn(ctx, id, WayKey, address)
}

// countedSignIn is what the tries of one wait have in common: a member
// that differs among them is left blank.
type countedSignIn struct {
	user, way, address string
	until, last, tries int64
}

// signIn counts a refused sign-in under what makes it wait, and reports
// whether it is the first of its time. count says whether the first is
// counted too.
func (g *refusing) signIn(key, user, way, address string, now, until int64, count bool) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	have := g.signIns[key]
	first := have == nil
	if have != nil && now > have.until && have.tries == 0 {
		first = true
	}
	if first {
		have = &countedSignIn{user: user, way: way, address: address, until: until}
		if g.signIns == nil {
			g.signIns = map[string]*countedSignIn{}
		}
		g.signIns[key] = have
		g.later()
		if !count {
			return true
		}
	}
	if have.user != user {
		have.user = ""
	}
	if have.address != address {
		have.address = ""
	}
	have.last = now
	have.until = max(have.until, until)
	have.tries++
	return first
}

// writeCountedSignIns writes the entries of the sign-ins that were
// counted.
func (s *Store) writeCountedSignIns(ctx context.Context, counted []*countedSignIn) {
	if len(counted) == 0 {
		return
	}
	_ = s.saveLog(ctx, len(counted), func(ctx context.Context, w *logTo) error {
		for _, one := range counted {
			if err := s.logSignIn(ctx, w, one.last, one.user, one.way, one.address, false); err != nil {
				return err
			}
			if _, err := w.ExecContext(ctx, "INSERT INTO fado_sign_in_tries (seq, tries) SELECT max(seq), ? FROM fado_sign_ins", one.tries); err != nil {
				return storageErr("record the tries of a sign-in", err)
			}
		}
		return nil
	})
}

func (g *signing) failed(now int64, keys ...string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, k := range keys {
		f := g.fails[k]
		if f == nil || now-f.last > 15*60 {
			f = &failures{}
			g.fails[k] = f
		}
		f.n++
		f.last = now
	}
}

func (g *signing) succeeded(keys ...string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, k := range keys {
		delete(g.fails, k)
	}
}

func tooMany(wait int64) *Error {
	minutes := (wait + 59) / 60
	return hintf(CodeTooManyAttempts, "", "too many sign-ins failed of late; the next is taken in "+strconv.FormatInt(minutes, 10)+" minute(s)",
		"wait, then try again")
}

// logSignIn writes an entry of the log of sign-ins. One that was let
// through is written with the session it made, by the writer, which takes
// the log's turn for it (ADR-0139, item 5); one that was refused belongs
// to no change, and is the log's writer's (keepSignIn).
func (s *Store) logSignIn(ctx context.Context, w execer, now int64, user, way, address string, ok bool) error {
	if ok {
		if err := s.logsTurn(ctx); err != nil {
			return storageErr("record the sign-in", err)
		}
	}
	if _, err := w.ExecContext(ctx, "INSERT INTO fado_sign_ins (at, user, way, address, ok) VALUES (?, ?, ?, ?, ?)", now, user, way, address, ok); err != nil {
		return storageErr("record the sign-in", err)
	}
	return nil
}

// keepSignIn has the log's writer save the entry of a sign-in that was
// refused, whether or not the caller still waits.
func (s *Store) keepSignIn(ctx context.Context, user, way, address string) error {
	now := s.now().Unix()
	return logErr("record the sign-in", s.saveLog(context.WithoutCancel(ctx), 1, func(ctx context.Context, w *logTo) error {
		return s.logSignIn(ctx, w, now, user, way, address, false)
	}))
}

// refuseSignIn records a refused sign-in, counts it and answers the
// refusal.
func (s *Store) refuseSignIn(ctx context.Context, user, way, address string) error {
	now := s.now().Unix()
	s.signingIn().failed(now, "u:"+user, "a:"+address)
	if err := s.keepSignIn(ctx, user, way, address); err != nil {
		return err
	}
	return refused()
}

// SessionCaller answers who a session belongs to: the principal a
// request sent with its token runs as, built from the user as it is now,
// and the session. A token the database does not know, a session that
// ended, unused too long or past its end, and the session of a disabled
// user all answer ErrUnknownKey, as a key does.
func (s *Store) SessionCaller(ctx context.Context, token string) (Principal, *Session, error) {
	id, sum, ok := splitToken(token, sessionPrefix)
	if !s.people.on || !ok {
		return Principal{}, nil, ErrUnknownKey
	}
	g := s.signingIn()
	now := s.now().Unix()
	g.mu.Lock()
	h := g.sessions[id]
	var held [sha256.Size]byte
	if h != nil {
		held = h.hash
	}
	g.mu.Unlock()
	if subtle.ConstantTimeCompare(sum[:], held[:]) != 1 || h == nil {
		return Principal{}, nil, ErrUnknownKey
	}
	s.people.mu.RLock()
	u := s.people.users[h.User]
	s.people.mu.RUnlock()
	g.mu.Lock()
	gone := h.EndedAt != 0 || now >= h.Ends || now-h.UsedAt >= h.Idle || u == nil || u.Disabled
	write := !gone && now-h.written >= touchEvery
	if !gone {
		h.UsedAt = now
		if write {
			h.written = now
		}
	}
	shown := h.Session
	g.mu.Unlock()
	if gone {
		return Principal{}, nil, ErrUnknownKey
	}
	if write {
		// The moment it was used is written now and then, for a server
		// that starts again.
		_ = s.writeUsers(ctx, func(w execer, _ int64) error {
			_, err := w.ExecContext(ctx, "UPDATE fado_sessions SET used_at = ? WHERE id = ?", now, id)
			return err
		}, func() {})
	}
	return Principal{ID: u.ID, Kind: u.Kind, Groups: u.Groups, System: u.System, Outside: u.Outside}, &shown, nil
}

// SignOut ends the session of a token. A token that holds nothing ends
// nothing.
func (s *Store) SignOut(ctx context.Context, token string) error {
	p, sess, err := s.SessionCaller(ctx, token)
	if err != nil {
		return nil
	}
	return s.endSession(ctx, sess.ID, p.ID)
}

func (s *Store) endSession(ctx context.Context, id, by string) error {
	g := s.signingIn()
	return s.writeUsers(ctx, func(w execer, now int64) error {
		_, err := w.ExecContext(ctx, "UPDATE fado_sessions SET ended_at = ?, ended_by = ? WHERE id = ? AND ended_at = 0", now, by, id)
		if err != nil {
			return storageErr("end the session", err)
		}
		g.mu.Lock()
		if h := g.sessions[id]; h != nil {
			h.EndedAt, h.EndedBy = now, by
		}
		g.mu.Unlock()
		return nil
	}, func() {})
}

// Sessions lists the sessions of a user that still hold, oldest first.
// user left empty is the caller. A database administrator may ask of any
// user, and a user of itself.
func (s *Store) Sessions(ctx context.Context, user string, opts ...Option) ([]*Session, error) {
	o, e := s.known(ctx, opts, "list sessions")
	if e != nil {
		return nil, e
	}
	if user == "" {
		user = o.principal.ID
	}
	if !o.principal.in(GroupAdministrators) && o.principal.ID != user {
		e := hintf(CodeForbidden, "", who(o.principal)+" may not list the sessions of "+strconv.Quote(user),
			"a user lists its own; the sessions of another are for the members of the system group "+GroupAdministrators)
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
	g := s.signingIn()
	now := s.now().Unix()
	list := []*Session{}
	g.mu.Lock()
	for _, h := range g.sessions {
		if h.User == user && h.EndedAt == 0 && now < h.Ends && now-h.UsedAt < h.Idle {
			one := h.Session
			list = append(list, &one)
		}
	}
	g.mu.Unlock()
	sort.Slice(list, func(i, j int) bool {
		if list[i].CreatedAt != list[j].CreatedAt {
			return list[i].CreatedAt < list[j].CreatedAt
		}
		return list[i].ID < list[j].ID
	})
	return list, nil
}

// EndSession ends a session by its id: the next request with it is
// refused. A database administrator ends any, and a user its own.
// Ending one that has ended changes nothing.
func (s *Store) EndSession(ctx context.Context, id string, opts ...Option) error {
	o, e := s.known(ctx, opts, "end a session")
	if e != nil {
		return e
	}
	if e := refuseAt(o, "change to a session"); e != nil {
		return e
	}
	g := s.signingIn()
	g.mu.Lock()
	h := g.sessions[id]
	g.mu.Unlock()
	if h == nil || (!o.principal.in(GroupAdministrators) && h.User != o.principal.ID) {
		return &Error{Code: CodeUnknownSession, Message: "the database has no session " + strconv.Quote(id), Hint: "a session is named by its id, as list_sessions shows it", Path: "/session"}
	}
	if h.EndedAt != 0 {
		return nil
	}
	return s.endSession(ctx, id, o.principal.ID)
}

// SignIns lists the log of sign-ins, oldest first, refused ones among
// them. It is a database administrator's.
func (s *Store) SignIns(ctx context.Context, f SignInFilter, opts ...Option) ([]SignInEntry, error) {
	if _, e := s.keeper(ctx, opts, "read the log of sign-ins"); e != nil {
		return nil, e
	}
	if f.Limit <= 0 || f.Limit > 1000 {
		f.Limit = 1000
	}
	s.keepCounts(context.WithoutCancel(ctx), false)
	query := "SELECT seq, at, user, way, address, ok, (SELECT tries FROM fado_sign_in_tries t WHERE t.seq = fado_sign_ins.seq) FROM fado_sign_ins WHERE seq > ? AND at >= ?"
	args := []any{f.After, f.Since}
	if f.User != "" {
		query += " AND user = ?"
		args = append(args, f.User)
	}
	query += " ORDER BY seq LIMIT ?"
	args = append(args, f.Limit)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, storageErr("read the sign-ins", err)
	}
	defer rows.Close()
	out := []SignInEntry{}
	for rows.Next() {
		var e SignInEntry
		var tries sql.NullInt64
		if err := rows.Scan(&e.Seq, &e.At, &e.User, &e.Way, &e.Address, &e.OK, &tries); err != nil {
			return nil, storageErr("read a sign-in", err)
		}
		e.Tries = tries.Int64
		out = append(out, e)
	}
	return out, rows.Err()
}
