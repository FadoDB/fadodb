package store

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/FadoDB/fadodb/internal/model"
	"github.com/FadoDB/fadodb/internal/secret"
)

// The kinds of change to a connection (ADR-0126, item 2; ADR-0134, item
// 3; ADR-0138, item 6).
const (
	ConnectionSecretSet   = "secret_set"
	ConnectionSecretsUsed = "secrets_used"
	ConnectionLimitSet    = "limit_set"
	// An own secret that was taken away, and a limit that is near or
	// reached, which nobody did (ADR-0147, items 6 and 8).
	ConnectionSecretRemoved = "secret_removed"
	ConnectionLimitNear     = "limit_near"
	ConnectionLimitReached  = "limit_reached"
)

// Whose secrets the requests over a connection go with (ADR-0134, item
// 3): the server's, which the operator gives, or the organisation's own,
// which its administrator sets on a connection the operator lends.
const (
	SecretsServer = "server"
	SecretsOwn    = "own"
)

// secretFunc gives the value of a secret of a connection.
type secretFunc = func(ctx context.Context, connection, name string) (string, error)

// connectionsDDL makes the table of the changes to connections: who set
// which secret of which connection, and when, never its value. A
// connection is no record of its own: the definitions name it.
var connectionsDDL = []string{
	`CREATE TABLE IF NOT EXISTS fado_connection_changes (seq INTEGER PRIMARY KEY AUTOINCREMENT, connection TEXT NOT NULL, what TEXT NOT NULL, at INTEGER NOT NULL, by_id TEXT NOT NULL, by_kind TEXT NOT NULL, by_for TEXT NOT NULL, detail TEXT NOT NULL)`,
	`CREATE INDEX IF NOT EXISTS fado_connection_changes_connection ON fado_connection_changes (connection, seq)`,
}

// connectionNamed says whether an inlet or an action of the database names
// the connection, and gives the name as the definition spells it.
func (s *Store) connectionNamed(name string) (string, bool) {
	s.cmu.RLock()
	defer s.cmu.RUnlock()
	for _, in := range s.inlets {
		if !in.removed && strings.EqualFold(in.spec.Connection, name) {
			return in.spec.Connection, true
		}
	}
	for _, a := range s.actions {
		if a.spec != nil && strings.EqualFold(a.spec.Connection, name) {
			return a.spec.Connection, true
		}
	}
	return "", false
}

// SetSecret sets one secret of a connection that a definition of the
// database names, for a database administrator (ADR-0126, item 2). The
// host program writes it where it reads secrets, whole, in place of the
// old one; the database keeps who set which secret and when, never the
// value, and the answer holds none. A secret the operator gives in the
// environment is refused: a file would shadow it.
func (s *Store) SetSecret(ctx context.Context, connection, name, value string, opts ...Option) error {
	o, e := s.keeper(ctx, opts, "set a secret")
	if e != nil {
		return e
	}
	if e := refuseAt(o, "secret"); e != nil {
		return e
	}
	if s.setSecretFn == nil && s.setOwnSecretFn == nil {
		return hintf(CodeNotSupported, "", "this process sets no secret by a command",
			"a server started with a directory of secrets (fadodb serve --secrets-dir) writes them; otherwise the operator puts the file in that directory or the variable in the environment")
	}
	if reason := model.NameReason(connection); reason != "" {
		return &Error{Code: CodeBadValue, Path: "/connection", Message: "the connection " + strconv.Quote(connection) + " " + reason}
	}
	if reason := model.NameReason(name); reason != "" {
		return &Error{Code: CodeBadValue, Path: "/secret", Message: "the secret " + strconv.Quote(name) + " " + reason}
	}
	if value == "" {
		return &Error{Code: CodeRequired, Path: "/value", Message: "a secret needs a value"}
	}
	if len(value) > secret.Max {
		return &Error{Code: CodeOutOfRange, Path: "/value", Message: "a secret is at most " + strconv.Itoa(secret.Max) + " bytes"}
	}
	spelled, ok := s.connectionNamed(connection)
	if !ok {
		e := hintf(CodeUnknownConnection, "", "no inlet or action of the database names the connection "+strconv.Quote(connection),
			"list_inlets and list_actions give the connections; a secret is set for one a definition reads")
		e.Path = "/connection"
		return e
	}
	// On a connection the operator lends, the secret is the
	// organisation's own and the operator's is not touched (ADR-0134,
	// item 2). So it is on one that goes with the own secrets still, when
	// the operator lends it no more.
	set, said := s.setSecretFn, map[string]string{"secret": name}
	if used, _ := s.chosenSecrets(spelled); s.isLent(spelled) || used == SecretsOwn {
		set, said["secrets"] = s.setOwnSecretFn, SecretsOwn
	}
	if set == nil {
		e := hintf(CodeNotSupported, "", "this process sets no secret of the connection "+strconv.Quote(spelled)+" by a command", "the program that opens the database gives Open a function for it")
		e.Path = "/connection"
		return e
	}
	detail, _ := json.Marshal(said)
	return s.writeUsers(ctx, func(w execer, now int64) error {
		if _, err := w.ExecContext(ctx, "INSERT INTO fado_connection_changes (connection, what, at, by_id, by_kind, by_for, detail) VALUES (?, ?, ?, ?, ?, ?, ?)",
			spelled, ConnectionSecretSet, now, o.principal.ID, o.principal.Kind, o.principal.For, string(detail)); err != nil {
			return storageErr("record the change of a connection", err)
		}
		// Written last, inside the transaction: a secret that cannot be
		// written leaves no change behind.
		if err := set(ctx, spelled, name, value); err != nil {
			if errors.Is(err, secret.ErrHeldInEnvironment) {
				e := hintf(CodeConflict, "", "the secret "+strconv.Quote(name)+" of "+strconv.Quote(spelled)+" is given in the server's environment, which is the operator's",
					"the operator changes it there, or takes it out of the environment so that it can be set here")
				e.Path = "/secret"
				return e
			}
			return &Error{Code: CodeStorage, Path: "/secret", Message: "the secret could not be written: " + err.Error()}
		}
		return nil
	}, func() {})
}

// RemoveSecret takes the organisation's own secret of a connection away,
// for a database administrator (ADR-0147, item 8). It is refused while
// requests go with the own secrets, since they would fail: the server's
// are chosen first. Of the operator's secrets it takes none.
func (s *Store) RemoveSecret(ctx context.Context, connection, name string, opts ...Option) error {
	o, e := s.keeper(ctx, opts, "take a secret away")
	if e != nil {
		return e
	}
	if e := refuseAt(o, "secret"); e != nil {
		return e
	}
	c, e := s.connectionFor(connection, false)
	if e != nil {
		return e
	}
	used, _ := s.chosenSecrets(c.name)
	switch {
	case !s.isLent(c.name) && used != SecretsOwn:
		e := hintf(CodeNotAllowed, "", "the connection "+strconv.Quote(c.name)+" has the server's secrets alone, which are the operator's to take away", "remove_secret takes away the organisation's own secret of a connection the server lends its secrets for")
		e.Path = "/connection"
		return e
	case used == SecretsOwn:
		e := hintf(CodeConflict, "", "the requests over the connection "+strconv.Quote(c.name)+" go with the organisation's own secrets", "choose the server's first, with set_connection")
		e.Path = "/connection"
		return e
	case s.removeOwnSecretFn == nil:
		return hintf(CodeNotSupported, "", "this process takes no secret away by a command", "the program that opens the database gives Open a function for it")
	}
	if !slices.ContainsFunc(c.secrets, func(has string) bool { return strings.EqualFold(has, name) }) || !isThere(s.ownSecretFn, c.name, name) {
		return &Error{Code: CodeSecretUnavailable, Path: "/secret", Message: "the organisation has no secret " + strconv.Quote(name) + " of its own on the connection " + strconv.Quote(c.name)}
	}
	detail, _ := json.Marshal(map[string]string{"secret": name, "secrets": SecretsOwn})
	return s.writeUsers(ctx, func(w execer, now int64) error {
		// Asked again under the writer: nobody chose the own ones meanwhile.
		if used, _ := s.chosenSecrets(c.name); used == SecretsOwn {
			return hintf(CodeConflict, "", "the requests over the connection "+strconv.Quote(c.name)+" go with the organisation's own secrets", "choose the server's first, with set_connection")
		}
		if _, err := w.ExecContext(ctx, "INSERT INTO fado_connection_changes (connection, what, at, by_id, by_kind, by_for, detail) VALUES (?, ?, ?, ?, ?, ?, ?)",
			c.name, ConnectionSecretRemoved, now, o.principal.ID, o.principal.Kind, o.principal.For, string(detail)); err != nil {
			return storageErr("record the change of a connection", err)
		}
		if err := s.removeOwnSecretFn(ctx, c.name, name); err != nil {
			return &Error{Code: CodeStorage, Path: "/secret", Message: "the secret could not be taken away: " + err.Error()}
		}
		return nil
	}, func() {})
}

// readLent checks the connections the operator lends its secrets for: a
// name each, none twice, and a way to read and to write the
// organisation's own secrets (ADR-0134, item 1).
func readLent(o Options) (map[string]string, *Error) {
	if len(o.Lent) == 0 {
		return nil, nil
	}
	if o.OwnSecret == nil || o.SetOwnSecret == nil {
		return nil, errf(CodeBadValue, "", "a connection is lent beside secrets of the organisation's own: give OwnSecret and SetOwnSecret with Lent")
	}
	lent := make(map[string]string, len(o.Lent))
	for _, name := range o.Lent {
		if reason := model.NameReason(name); reason != "" {
			return nil, errf(CodeBadValue, "", "Lent has %q, which no definition can name: %s", name, reason)
		}
		lent[strings.ToLower(name)] = name
	}
	return lent, nil
}

// isLent says whether the operator lends its secrets of the connection.
func (s *Store) isLent(connection string) bool {
	_, lent := s.lent[strings.ToLower(connection)]
	return lent
}

// secretsChoice is a choice of whose secrets a connection goes with, and
// who made it when. It is never changed in place.
type secretsChoice struct {
	secrets string
	by      Defined
}

// loadChoices reads the last choice for every connection into memory, as
// the users are kept there: it is asked at every request and at every
// message of an inlet. SetConnection writes it with the change it keeps.
func (s *Store) loadChoices(ctx context.Context) error {
	rows, err := s.writer.QueryContext(ctx, "SELECT connection, at, by_id, by_kind, by_for, detail FROM fado_connection_changes WHERE what = ? ORDER BY seq", ConnectionSecretsUsed)
	if err != nil {
		return storageErr("read whose secrets the connections go with", err)
	}
	defer rows.Close()
	choices := map[string]*secretsChoice{}
	for rows.Next() {
		var connection, detail string
		c := &secretsChoice{}
		if err := rows.Scan(&connection, &c.by.At, &c.by.By, &c.by.Kind, &c.by.For, &detail); err != nil {
			return storageErr("read whose secrets the connections go with", err)
		}
		var said struct {
			Secrets string `json:"secrets"`
		}
		if err := json.Unmarshal([]byte(detail), &said); err != nil || said.Secrets != SecretsOwn && said.Secrets != SecretsServer {
			// Taken for neither: whoever would pay was asked for.
			return &Error{Code: CodeStorage, Message: "the choice of the secrets of the connection " + connection + " does not read"}
		}
		c.secrets = said.Secrets
		choices[strings.ToLower(connection)] = c
	}
	if err := rows.Err(); err != nil {
		return storageErr("read whose secrets the connections go with", err)
	}
	s.choices.Store(&choices)
	return nil
}

// chosenSecrets is the last choice of whose secrets a connection goes
// with, and who made it; SecretsServer and nil when nobody chose. The
// names are matched without regard to case, as every name is: a
// definition written with another case is no other connection.
func (s *Store) chosenSecrets(connection string) (string, *Defined) {
	if choices := s.choices.Load(); choices != nil {
		if c := (*choices)[strings.ToLower(connection)]; c != nil {
			return c.secrets, &c.by
		}
	}
	return SecretsServer, nil
}

// secretsOf says whose secrets the requests over a connection go with
// now, and gives the function that reads them, nil when this process has
// none (ADR-0134, items 3 and 4). It is asked at every request. What was
// chosen is used and nothing else: own secrets that are not there are not
// replaced by the server's, whoever would then pay.
func (s *Store) secretsOf(connection string) (string, secretFunc) {
	used, _ := s.chosenSecrets(connection)
	switch {
	case used != SecretsOwn:
		return used, s.secretFn
	case s.ownSecretFn == nil:
		return used, readsNoOwn
	}
	return used, s.ownSecretFn
}

// readsNoOwn is how a process given no way to read the organisation's own
// secrets answers for one.
func readsNoOwn(context.Context, string, string) (string, error) {
	return "", errors.New("the connection goes with the organisation's own secrets, and this process reads none")
}

// secret answers one secret of a connection, of whoever's it goes with.
func (s *Store) secret(ctx context.Context, connection, name string) (string, error) {
	_, find := s.secretsOf(connection)
	if find == nil {
		return "", errors.New("this process supplies no secrets")
	}
	return find(ctx, connection, name)
}

// ConnectionInfo is one connection as list_connections tells it
// (ADR-0134, item 5). It never holds a secret.
type ConnectionInfo struct {
	// Name is the connection as the definitions spell it, or as the
	// host program does when none names it.
	Name string `json:"name"`
	// Lent says the operator lends its secrets, so that the connection
	// may go with the organisation's own in their place.
	Lent bool `json:"lent"`
	// Secrets says whose secrets its requests go with, server or own,
	// and Chosen who chose them and when, absent when nobody has.
	Secrets string   `json:"secrets"`
	Chosen  *Defined `json:"chosen,omitempty"`
	// SecretsThere says, for each secret the definitions read over the
	// connection, whether the ones it goes with are there now, and
	// OwnThere whether the organisation's own are.
	SecretsThere []SecretSeen `json:"secrets_there,omitempty"`
	OwnThere     []SecretSeen `json:"own_there,omitempty"`
	// With is the connection this one is counted with, by the name the
	// list has it under, absent for one that is counted on its own. Limits
	// are then those of both together, and Resting this one's alone
	// (ADR-0141, item 8).
	With string `json:"with,omitempty"`
	// Counts are the names of what is counted in the replies, absent
	// when the replies are not counted, and Cost the name usage has for
	// what they cost, absent when nothing says it. The rates are told to
	// nobody (ADR-0138, item 5).
	Counts []string `json:"counts,omitempty"`
	Cost   string   `json:"cost,omitempty"`
	// Limits are how much a month may use, by whose secrets the requests
	// go with, and Resting how many actions wait because it is used up
	// (ADR-0138, item 12).
	Limits  map[string]*ConnectionLimit `json:"limits,omitempty"`
	Resting int64                       `json:"resting,omitempty"`
	// Most is the highest limit anybody may set for the server's secrets,
	// and Included how much of a month the operator gives, which stops
	// nothing; each absent when the operator says none. They are in Cost,
	// or in the counts added up without one (ADR-0147, items 4 and 5).
	Most     *float64 `json:"most,omitempty"`
	Included *float64 `json:"included,omitempty"`
}

// ConnectionLimit is how much a month may use over a connection with one
// set of secrets, together with those counted with it. Of are the names
// of the numbers it adds up, the cost or the counts, and Used their sum
// in this month. Reached says that nothing more is sent, also when the
// numbers it was set in are counted no more. Set is who set it and when,
// absent for the one the operator gives.
type ConnectionLimit struct {
	Amount  float64  `json:"amount"`
	Of      []string `json:"of"`
	Used    float64  `json:"used"`
	Reached bool     `json:"reached"`
	Set     *Defined `json:"set,omitempty"`
}

// Connections lists the connections the inlets and the actions of the
// database name, and those the host program lends or counts, by name, for
// a database administrator (ADR-0134, item 5).
func (s *Store) Connections(ctx context.Context, opts ...Option) ([]ConnectionInfo, error) {
	if _, e := s.keeper(ctx, opts, "list the connections"); e != nil {
		return nil, e
	}
	reads := s.connectionReads()
	for key, name := range s.lent {
		if reads[key] == nil {
			reads[key] = &connectionRead{name: name}
		}
	}
	for key, u := range s.uses {
		if reads[key] == nil {
			reads[key] = &connectionRead{name: u.connection}
		}
	}
	for _, l := range *s.monthLimits.Load() {
		if key := strings.ToLower(l.connection); reads[key] == nil {
			reads[key] = &connectionRead{name: l.connection}
		}
	}
	keys := make([]string, 0, len(reads))
	for key := range reads {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]ConnectionInfo, 0, len(keys))
	for _, key := range keys {
		info, err := s.connectionInfo(ctx, reads[key])
		if err != nil {
			return nil, err
		}
		out = append(out, *info)
	}
	return out, nil
}

// connectionRead is a connection with the secrets the definitions read
// over it, in their order by name.
type connectionRead struct {
	name    string
	secrets []string
}

// connectionReads answers the connections the definitions name, by name
// in small letters.
func (s *Store) connectionReads() map[string]*connectionRead {
	s.cmu.RLock()
	defer s.cmu.RUnlock()
	out := map[string]*connectionRead{}
	add := func(connection string, secrets ...string) {
		if connection == "" {
			return
		}
		key := strings.ToLower(connection)
		c := out[key]
		if c == nil {
			c = &connectionRead{name: connection}
			out[key] = c
		}
	each:
		for _, name := range secrets {
			for _, have := range c.secrets {
				if strings.EqualFold(have, name) {
					continue each
				}
			}
			c.secrets = append(c.secrets, name)
		}
	}
	for _, name := range s.actionOrder {
		if a := s.actions[strings.ToUpper(name)]; a != nil && a.spec != nil {
			add(a.spec.Connection, a.reads...)
		}
	}
	for _, in := range s.inlets {
		if in.removed {
			continue
		}
		if in.spec.Proof.Secret == "" {
			add(in.spec.Connection)
			continue
		}
		add(in.spec.Connection, in.spec.Proof.Secret)
	}
	for _, c := range out {
		sort.Strings(c.secrets)
	}
	return out
}

func (s *Store) connectionInfo(ctx context.Context, c *connectionRead) (*ConnectionInfo, error) {
	used, chosen := s.chosenSecrets(c.name)
	info := &ConnectionInfo{Name: c.name, Lent: s.isLent(c.name), Secrets: used, Chosen: chosen, SecretsThere: s.secretsSeen(c.name, c.secrets)}
	if info.Lent || used == SecretsOwn {
		for _, name := range c.secrets {
			info.OwnThere = append(info.OwnThere, SecretSeen{Name: name, There: isThere(s.ownSecretFn, c.name, name)})
		}
	}
	if u := s.uses[strings.ToLower(c.name)]; u != nil {
		for _, n := range u.counts {
			info.Counts = append(info.Counts, n.name)
		}
		if u.cost != nil {
			info.Cost = u.cost.name
		}
		if u.with != nil {
			// The one it is counted with is counted, so that it is found.
			if with, _ := s.connectionFor(u.with.connection, true); with != nil {
				info.With = with.name
			}
		}
		if head := u.head(); head.most != nil {
			most := head.most.amount
			info.Most = &most
		}
		info.Included = u.head().included
	}
	now := s.now()
	for _, secrets := range []string{SecretsServer, SecretsOwn} {
		l := s.limitOf(c.name, secrets)
		if l == nil {
			continue
		}
		sum, _, err := s.usedInMonth(ctx, now, c.name, secrets, l.of, true)
		if err != nil {
			return nil, err
		}
		limit := &ConnectionLimit{Amount: l.amount, Of: l.of, Used: sum, Reached: s.atLimit(ctx, now, c.name, secrets, true) != nil}
		if l.by.At != 0 {
			set := l.by
			limit.Set = &set
		}
		if info.Limits == nil {
			info.Limits = make(map[string]*ConnectionLimit, 2)
		}
		info.Limits[secrets] = limit
	}
	if info.Limits != nil {
		var err error
		if info.Resting, err = s.restingOver(ctx, c.name); err != nil {
			return nil, err
		}
	}
	return info, nil
}

// ConnectionChange is what SetConnection changes. Secrets says whose
// secrets the requests go with, SecretsServer or SecretsOwn, "" to leave
// it as it is. Limits gives, by whose secrets, how much a month may use
// (ADR-0138, item 6): nil takes the limit away, and one that is not named
// stays.
type ConnectionChange struct {
	Secrets string
	Limits  map[string]*float64
}

// SetConnection says whose secrets the requests over a connection go
// with, the server's or the organisation's own, and how much a month may
// use with each, for a database administrator (ADR-0134, item 3; ADR-0138,
// item 6). A limit is one for all the connections that are counted
// together, over whichever of them it is set (ADR-0141, item 6). It holds
// from the next request. The own secrets are chosen once every secret the
// definitions read is among them, so that a choice does not stop what
// works. A limit is set by a person and by nobody else. The actions that
// wait at a limit are looked at again after any change.
func (s *Store) SetConnection(ctx context.Context, connection string, change ConnectionChange, opts ...Option) (*ConnectionInfo, error) {
	o, e := s.keeper(ctx, opts, "say whose secrets a connection goes with, or set its limit")
	if e != nil {
		return nil, e
	}
	if e := refuseAt(o, "connection"); e != nil {
		return nil, e
	}
	secrets := change.Secrets
	switch {
	case secrets == "" && len(change.Limits) == 0:
		return nil, &Error{Code: CodeRequired, Path: "/secrets", Message: "say whose secrets the connection goes with, or give limits"}
	case secrets != "" && secrets != SecretsOwn && secrets != SecretsServer:
		return nil, &Error{Code: CodeNotInValues, Path: "/secrets", Message: "the secrets of a connection are " + SecretsOwn + " or " + SecretsServer + ", not " + strconv.Quote(secrets)}
	}
	c, e := s.connectionFor(connection, secrets == "")
	if e != nil {
		return nil, e
	}
	info, err := s.connectionInfo(ctx, c)
	if err != nil {
		return nil, err
	}
	limits, e := s.newLimits(o.principal, c.name, change.Limits)
	if e != nil {
		return nil, e
	}
	if secrets != "" {
		if e := s.maySwitch(c.name, info, secrets); e != nil {
			return nil, e
		}
	}
	switches := secrets != "" && info.Secrets != secrets
	if !switches && len(limits) == 0 {
		return info, nil
	}
	// What is one for several is kept with the one the others are counted
	// with, whichever it was set over.
	limited := c.name
	if u := s.uses[strings.ToLower(c.name)]; u != nil && len(u.head().keys) > 1 {
		limited = u.head().connection
	}
	by := Defined{By: o.principal.ID, Kind: o.principal.Kind, For: o.principal.For}
	made := &secretsChoice{secrets: secrets}
	if err := s.writeUsers(ctx, func(w execer, now int64) error {
		by.At = now
		record := func(connection, what string, said any) error {
			detail, err := json.Marshal(said)
			if err != nil {
				return &Error{Code: CodeStorage, Message: "write the change of a connection: " + err.Error()}
			}
			_, err = w.ExecContext(ctx, "INSERT INTO fado_connection_changes (connection, what, at, by_id, by_kind, by_for, detail) VALUES (?, ?, ?, ?, ?, ?, ?)",
				connection, what, now, by.By, by.Kind, by.For, string(detail))
			return storageErr("record the change of a connection", err)
		}
		if switches {
			if err := record(c.name, ConnectionSecretsUsed, map[string]string{"secrets": secrets}); err != nil {
				return err
			}
		}
		for _, l := range limits {
			if err := record(limited, ConnectionLimitSet, l); err != nil {
				return err
			}
		}
		return s.lookAgain(ctx, w, "")
	}, func() {
		// One change is written at a time, so each map is copied and put
		// in place whole, and a request reads it without waiting.
		made.by = by
		if switches {
			choices := map[string]*secretsChoice{}
			if had := s.choices.Load(); had != nil {
				choices = maps.Clone(*had)
			}
			choices[strings.ToLower(c.name)] = made
			s.choices.Store(&choices)
		}
		if len(limits) > 0 {
			kept := maps.Clone(*s.monthLimits.Load())
			for _, l := range limits {
				l.put(kept, &monthLimit{connection: limited, by: by})
			}
			s.monthLimits.Store(&kept)
		}
		s.resting.Store(false)
	}); err != nil {
		return nil, err
	}
	s.wakeWorker()
	return s.connectionInfo(ctx, c)
}

// connectionFor finds the connection a change is for, as the definitions
// spell it. A limit may also be set on one that only the host program
// counts, before an action names it, and taken off one that has it still.
func (s *Store) connectionFor(name string, limit bool) (*connectionRead, *Error) {
	key := strings.ToLower(name)
	if c := s.connectionReads()[key]; c != nil {
		return c, nil
	}
	if limit {
		if u := s.uses[key]; u != nil {
			return &connectionRead{name: u.connection}, nil
		}
		for _, secrets := range []string{SecretsServer, SecretsOwn} {
			if l := s.limitOf(name, secrets); l != nil {
				return &connectionRead{name: l.connection}, nil
			}
		}
	}
	e := hintf(CodeUnknownConnection, "", "no inlet or action of the database names the connection "+strconv.Quote(name), "list_connections gives the connections")
	e.Path = "/connection"
	return nil, e
}

// maySwitch refuses a choice of secrets on a connection that has one set,
// and the choice of own ones that are not all there.
func (s *Store) maySwitch(name string, info *ConnectionInfo, secrets string) *Error {
	if !info.Lent {
		e := hintf(CodeNotAllowed, "", "the connection "+strconv.Quote(name)+" has one set of secrets: the server lends none for it", "set_secret sets a secret of it; the operator lends a connection in the settings, with outbound.lent")
		e.Path = "/connection"
		return e
	}
	if secrets != SecretsOwn || info.Secrets == secrets {
		return nil
	}
	for _, seen := range info.OwnThere {
		if !seen.There {
			e := hintf(CodeSecretUnavailable, seen.Name, "the organisation's own secret "+seen.Name+" of the connection "+name+" is not set", "a person sets it first with set_secret, then chooses it")
			e.Path = "/secrets"
			return e
		}
	}
	return nil
}

// newLimits reads the limits of a change and answers those that change
// something, as they are kept: each in what the replies are measured in
// now (ADR-0138, items 6, 7 and 11), and for all the connections that are
// counted together, whose older limits it replaces (ADR-0141, items 6
// and 11).
func (s *Store) newLimits(by Principal, name string, given map[string]*float64) ([]limitDetail, *Error) {
	if len(given) == 0 {
		return nil, nil
	}
	bad := func(code, secrets, message, hint string) ([]limitDetail, *Error) {
		e := hintf(code, "", message, hint)
		e.Path = "/limits" + secrets
		return nil, e
	}
	if by.Kind == ActorAgent || by.Kind == ActorService {
		// What stops an agent is not the agent's to move.
		return bad(CodeForbidden, "", who(by)+" may not set the limit of a connection: only a person does", "an administrator sets it themselves, in Studio or at a terminal")
	}
	u, all, limits := s.uses[strings.ToLower(name)], s.together(name), *s.monthLimits.Load()
	var shared []string
	if len(all) > 1 {
		shared = u.head().names
	}
	hasOwn := slices.ContainsFunc(all, func(key string) bool {
		used, _ := s.chosenSecrets(key)
		return used == SecretsOwn || s.isLent(key)
	})
	var out []limitDetail
	for _, secrets := range slices.Sorted(maps.Keys(given)) {
		amount, had := given[secrets], limits[limitKey(all[0], secrets)]
		older := slices.ContainsFunc(all[1:], func(key string) bool { return limits[limitKey(key, secrets)] != nil })
		switch {
		case secrets != SecretsOwn && secrets != SecretsServer:
			return bad(CodeNotInValues, "/"+secrets, "a limit is for "+SecretsOwn+" or "+SecretsServer+" secrets, not "+strconv.Quote(secrets), "")
		case amount == nil:
			if had != nil || older {
				out = append(out, limitDetail{Secrets: secrets, For: shared})
			}
			continue
		case !(*amount >= 0) || math.IsInf(*amount, 0):
			return bad(CodeOutOfRange, "/"+secrets, "a limit is a number of 0 or more", "null takes the limit away")
		case u == nil:
			return bad(CodeNotAllowed, "/"+secrets, "what is used over the connection "+strconv.Quote(name)+" is not counted, so no limit can be kept", "the operator counts it in the settings, with outbound.usage")
		case secrets == SecretsServer && u.head().most != nil && *amount > u.head().most.amount:
			return bad(CodeOutOfRange, "/"+secrets, "the limit is above the most that whoever runs the server allows over the connection "+strconv.Quote(name)+" in a month", "list_connections says how much that is, as most; the operator changes it in the settings, with outbound.usage")
		case secrets == SecretsOwn && !hasOwn:
			return bad(CodeNotAllowed, "/"+secrets, "the connection "+strconv.Quote(name)+" has one set of secrets, the server's", "give the limit as server")
		}
		of := u.measure(secrets)
		if older || had == nil || had.amount != *amount || !slices.Equal(had.of, of) {
			out = append(out, limitDetail{Secrets: secrets, Limit: amount, Of: of, For: shared})
		}
	}
	return out, nil
}
