package store

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/FadoDB/fadodb/internal/model"
	"github.com/FadoDB/fadodb/internal/secret"
)

// The kinds of change to a connection (ADR-0126, item 2).
const ConnectionSecretSet = "secret_set"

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
	if s.setSecretFn == nil {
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
	detail, _ := json.Marshal(map[string]string{"secret": name})
	return s.writeUsers(ctx, func(w execer, now int64) error {
		if _, err := w.ExecContext(ctx, "INSERT INTO fado_connection_changes (connection, what, at, by_id, by_kind, by_for, detail) VALUES (?, ?, ?, ?, ?, ?, ?)",
			spelled, ConnectionSecretSet, now, o.principal.ID, o.principal.Kind, o.principal.For, string(detail)); err != nil {
			return storageErr("record the change of a connection", err)
		}
		// Written last, inside the transaction: a secret that cannot be
		// written leaves no change behind.
		if err := s.setSecretFn(ctx, spelled, name, value); err != nil {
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
