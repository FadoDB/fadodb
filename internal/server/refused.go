package server

import (
	"context"
	"net/http"

	"github.com/FadoDB/fadodb/internal/command"
	"github.com/FadoDB/fadodb/internal/store"
)

// What the door does for the log of refusals (ADR-0136). The database
// keeps the refusal of every command it is given. The door tells it of
// two it is not given: a request with a key or a pass that no longer
// holds, and a tool that is withheld from agents. And the door tells
// whoever runs the server how many documents of a batch were refused, and
// of an entry that could not be written.

// refusalKeeper is a database that keeps a log of refusals. A *fado.DB is
// one.
type refusalKeeper interface {
	ExecNoted(ctx context.Context, p store.Principal, name string, object []byte) ([]byte, command.Note, error)
	KeepWithheld(ctx context.Context, p store.Principal, name string, object []byte) error
	KeepGone(ctx context.Context, name, credential string) error
}

// exec gives the database a command, and has it tell the request's line
// what came of its refusals.
func (d *Door) exec(ctx context.Context, p store.Principal, name string, object []byte, told *Request) ([]byte, error) {
	if d.keeper == nil {
		return d.db.Exec(ctx, p, name, object)
	}
	answer, note, err := d.keeper.ExecNoted(ctx, p, name, object)
	told.Note = note
	return answer, err
}

// gone tells the database of a request whose sender the door could not
// tell, so that a key that no longer holds names its user. The caller
// hears nothing of it.
func (d *Door) gone(r *http.Request, told *Request) {
	if d.keeper == nil {
		return
	}
	if credential, ok := bearer(r.Header.Get("Authorization")); ok {
		told.Note.Missing = d.keeper.KeepGone(r.Context(), told.Command, credential)
	}
}

// withheld tells the database that an agent called a command the door
// offers as no tool, and the line of the request which.
func (d *Door) withheld(ctx context.Context, p store.Principal, told *Request, name string, object []byte) {
	told.Command, told.Code = name, store.CodeNotAllowed
	if d.keeper != nil {
		told.Note.Missing = d.keeper.KeepWithheld(ctx, p, name, object)
	}
}
