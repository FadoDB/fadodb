package store

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"sort"
	"strconv"
	"strings"

	"github.com/FadoDB/fadodb/internal/model"
	"github.com/FadoDB/fadodb/internal/secret"
)

// The kinds of change to a connection (ADR-0126, item 2; ADR-0134, item
// 3).
const (
	ConnectionSecretSet   = "secret_set"
	ConnectionSecretsUsed = "secrets_used"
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
	// Counts are the names of what is counted in the replies, absent
	// when the replies are not counted.
	Counts []string `json:"counts,omitempty"`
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
	keys := make([]string, 0, len(reads))
	for key := range reads {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]ConnectionInfo, 0, len(keys))
	for _, key := range keys {
		out = append(out, *s.connectionInfo(reads[key]))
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

func (s *Store) connectionInfo(c *connectionRead) *ConnectionInfo {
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
	}
	return info
}

// SetConnection says whose secrets the requests over a connection go
// with, the server's or the organisation's own, for a database
// administrator (ADR-0134, item 3). It holds from the next request. The
// own ones are chosen once every secret the definitions read is among
// them, so that a choice does not stop what works.
func (s *Store) SetConnection(ctx context.Context, connection, secrets string, opts ...Option) (*ConnectionInfo, error) {
	o, e := s.keeper(ctx, opts, "say whose secrets a connection goes with")
	if e != nil {
		return nil, e
	}
	if e := refuseAt(o, "connection"); e != nil {
		return nil, e
	}
	if secrets != SecretsOwn && secrets != SecretsServer {
		return nil, &Error{Code: CodeNotInValues, Path: "/secrets", Message: "the secrets of a connection are " + SecretsOwn + " or " + SecretsServer + ", not " + strconv.Quote(secrets)}
	}
	c := s.connectionReads()[strings.ToLower(connection)]
	if c == nil {
		e := hintf(CodeUnknownConnection, "", "no inlet or action of the database names the connection "+strconv.Quote(connection), "list_connections gives the connections")
		e.Path = "/connection"
		return nil, e
	}
	if !s.isLent(c.name) {
		e := hintf(CodeNotAllowed, "", "the connection "+strconv.Quote(c.name)+" has one set of secrets: the server lends none for it", "set_secret sets a secret of it; the operator lends a connection in the settings, with outbound.lent")
		e.Path = "/connection"
		return nil, e
	}
	info := s.connectionInfo(c)
	if info.Secrets == secrets {
		return info, nil
	}
	if secrets == SecretsOwn {
		for _, seen := range info.OwnThere {
			if !seen.There {
				e := hintf(CodeSecretUnavailable, seen.Name, "the organisation's own secret "+seen.Name+" of the connection "+c.name+" is not set", "a person sets it first with set_secret, then chooses it")
				e.Path = "/secrets"
				return nil, e
			}
		}
	}
	detail, _ := json.Marshal(map[string]string{"secrets": secrets})
	made := &secretsChoice{secrets: secrets, by: Defined{By: o.principal.ID, Kind: o.principal.Kind, For: o.principal.For}}
	if err := s.writeUsers(ctx, func(w execer, now int64) error {
		made.by.At = now
		if _, err := w.ExecContext(ctx, "INSERT INTO fado_connection_changes (connection, what, at, by_id, by_kind, by_for, detail) VALUES (?, ?, ?, ?, ?, ?, ?)",
			c.name, ConnectionSecretsUsed, now, o.principal.ID, o.principal.Kind, o.principal.For, string(detail)); err != nil {
			return storageErr("record the change of a connection", err)
		}
		return nil
	}, func() {
		// One change is written at a time, so the map is copied and put
		// in place whole, and a request reads it without waiting.
		choices := map[string]*secretsChoice{}
		if had := s.choices.Load(); had != nil {
			choices = maps.Clone(*had)
		}
		choices[strings.ToLower(c.name)] = made
		s.choices.Store(&choices)
	}); err != nil {
		return nil, err
	}
	return s.connectionInfo(c), nil
}
