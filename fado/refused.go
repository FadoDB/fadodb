package fado

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/FadoDB/fadodb/internal/command"
	"github.com/FadoDB/fadodb/internal/store"
)

// A call that is refused is kept, whichever way it came (ADR-0136): the
// commands sent by name tell the store of it in Exec, and the calls of
// this package here, once each and after the refusal.

type (
	// Refusal is one entry of the log of refusals, and RefusalsFilter
	// what narrows it (Refusals).
	Refusal        = store.Refusal
	RefusalsFilter = store.RefusalsFilter
	// LogFilter narrows every log read as one, LogPage is an answer of it
	// and LogEntry one entry (Log).
	LogFilter = store.LogFilter
	LogPage   = store.LogPage
	LogEntry  = store.LogEntry
	// DeniedClient is the client a person did not allow to act for them,
	// on a UserChange.
	DeniedClient = store.DeniedClient
	// ExecNote is what ExecNoted tells beside the answer.
	ExecNote = command.Note
)

// ClientDenied is the kind of UserChange that keeps a person's No to a
// client that asked to act for them.
const ClientDenied = store.ClientDenied

// Refusals lists the log of refusals, oldest first (ADR-0136): every
// command the database refused, who sent it, on which document as it
// stood, with which values, and the rule that refused it. Whoever may
// read a document asks for the refused changes of it, by Class and ID,
// and is shown the values of the variables they may read; whoever may
// read a table asks for those of its rows. Every other question is a
// database administrator's, who is shown the names of the variables and
// not the values.
//
// A preview, a check and a trial leave no entry, and neither does a
// failure of the engine, nor a call that names no caller.
func (db *DB) Refusals(ctx context.Context, f RefusalsFilter, opts ...Option) ([]Refusal, error) {
	out, err := db.s.Refusals(ctx, f, opts...)
	if err != nil {
		db.refused(ctx, err, opts, store.Tried{Command: "refusals", Class: f.Class, ID: f.ID, Table: f.Table})
	}
	return out, err
}

// Log reads every log of the database as one, the newest entry first
// (ADR-0139, item 11): who did what, to what, when and how it ended, and
// never a value. It is a database administrator's, who sees of a document
// they may not read which step was taken, by whom and when. The Next of
// an answer, given back as After, goes on from where it ended.
func (db *DB) Log(ctx context.Context, f LogFilter, opts ...Option) (*LogPage, error) {
	out, err := db.s.Log(ctx, f, opts...)
	if err != nil {
		db.refused(ctx, err, opts, store.Tried{Command: "log", Class: f.Class, ID: f.ID, Table: f.Table})
	}
	return out, err
}

// ExecNoted is Exec for a program that serves the commands and keeps a
// log of its own: the note says how many documents of a batch were
// refused, and why the entry of a refusal could not be written.
func (db *DB) ExecNoted(ctx context.Context, p Principal, name string, object []byte) ([]byte, ExecNote, error) {
	return command.ExecNoted(ctx, db.s, p, name, object)
}

// KeepWithheld keeps in the log of refusals that a caller sent a command
// its door does not offer it, with the code not_allowed: the door refused
// it, and the database was not asked. It answers why the entry could not
// be written, when it could not.
func (db *DB) KeepWithheld(ctx context.Context, p Principal, name string, object []byte) error {
	return command.KeepWithheld(ctx, db.s, p, name, object)
}

// KeepGone keeps in the log of refusals that a request came with a key or
// a pass that no longer holds, with the code unauthenticated and the user
// it was of: a key that was revoked or has ended, or whose user is
// disabled, and the pass of an agent whose leave was ended. A door calls
// it for a request Authenticate or PassCaller did not let through, and
// tells its caller nothing of it. Anything else leaves no entry.
func (db *DB) KeepGone(ctx context.Context, name, credential string) error {
	return db.s.KeepGone(ctx, name, credential)
}

// KeepWrongKey keeps in the log of sign-ins that an agent or a service of
// the database signed in as itself with a key that does not hold or is
// not its own.
func (db *DB) KeepWrongKey(ctx context.Context, id, address string) error {
	return db.s.KeepWrongKey(ctx, id, address)
}

// refused keeps the refusal of a call. The entry that could not be
// written is told by the refusal itself, to a door that asks.
func (db *DB) refused(ctx context.Context, err error, opts []Option, t store.Tried) {
	_ = db.s.KeepRefusalOf(ctx, opts, t, err)
}

// refusedMany keeps the refusals of a batch of moves: of every document,
// when the call itself was refused.
func (db *DB) refusedMany(ctx context.Context, err error, opts []Option, t store.Tried, ids []string, moves []MoveOutcome) {
	if err == nil {
		_ = db.s.KeepMovesOf(ctx, opts, t, moves)
		return
	}
	refusal, ok := err.(*Error)
	if !ok || len(ids) == 0 {
		db.refused(ctx, err, opts, t)
		return
	}
	moves = make([]MoveOutcome, len(ids))
	for i, id := range ids {
		moves[i] = MoveOutcome{ID: id, Refusal: refusal}
	}
	_ = db.s.KeepMovesOf(ctx, opts, t, moves)
}

// named are the names definitions give themselves, with commas between.
func named(definitions ...[]byte) string {
	names := make([]string, 0, len(definitions))
	for _, definition := range definitions {
		var d struct {
			Name any `json:"name"`
		}
		if json.Unmarshal(definition, &d) != nil {
			continue
		}
		if name, ok := d.Name.(string); ok && name != "" {
			names = append(names, name)
		}
	}
	return strings.Join(names, ", ")
}

func one(variable string) []string {
	if variable == "" {
		return nil
	}
	return []string{variable}
}

func asked(groups []string) *[]string {
	if groups == nil {
		return nil
	}
	return &groups
}
