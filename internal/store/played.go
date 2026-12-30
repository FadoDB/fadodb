package store

import (
	"context"
	"encoding/json"
	"errors"
	"math"
)

// A command played as a test person (ADR-0137, item 23). In a sandbox the
// one who works there, or their agent, may do a step as a person made in
// that sandbox: the second pair of eyes a class asks for is then another
// user, with the groups of its own, and the class is tried as it will be
// used. The step is that person's everywhere, and who played them stands
// in a log of its own, which is written before the command is carried
// out: also a read and a refusal have their entry.
//
// A person who came from the server is never played, and a database that
// is no sandbox plays nobody.

// playedDDL makes the tables of the log: an entry for each command that
// was played, and the events such a command wrote, each with its entry.
var playedDDL = []string{
	`CREATE TABLE IF NOT EXISTS fado_played (seq INTEGER PRIMARY KEY AUTOINCREMENT, at INTEGER NOT NULL, by_id TEXT NOT NULL, by_kind TEXT NOT NULL, by_for TEXT NOT NULL, person TEXT NOT NULL,
		command TEXT NOT NULL, name TEXT NOT NULL, class TEXT NOT NULL, doc_id TEXT NOT NULL, tbl TEXT NOT NULL, user_id TEXT NOT NULL, grp TEXT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS fado_played_events (event_id TEXT PRIMARY KEY, played INTEGER NOT NULL)`,
}

const (
	insertPlayed      = "INSERT INTO fado_played (at, by_id, by_kind, by_for, person, command, name, class, doc_id, tbl, user_id, grp) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"
	insertPlayedEvent = "INSERT INTO fado_played_events (event_id, played) VALUES (?, ?)"
)

// HandedOn says that the command came through the server of a sandbox
// (SandboxSide.Caller): it alone may ask to be played as somebody else.
func (p Principal) HandedOn() bool { return p.handed }

// Play answers whom a command that is played runs as: the person it
// names, with the groups they have in the sandbox. That the caller plays
// them is in the log by then, with what the command does. A person who is
// not there, who is disabled, or who came from the server is refused.
func (s *Store) Play(ctx context.Context, p Principal, as string, t Tried) (Principal, error) {
	refused := func(code, message, hint string) (Principal, error) {
		return Principal{}, &Error{Code: code, Message: message, Hint: hint, Path: "/as"}
	}
	const another = "make a person to play with create_user and the same sandbox"
	if s.sandboxOf == "" || !s.people.on || !p.handed {
		return refused(CodeForbidden, "a person is played in a sandbox, by a command that names it to its server", "")
	}
	s.people.mu.RLock()
	u := s.people.users[as]
	s.people.mu.RUnlock()
	switch {
	case u == nil:
		return refused(CodeUnknownUser, "the sandbox has no person "+as, another)
	case u.Kind != ActorPerson:
		return refused(CodeForbidden, as+" is of the kind "+u.Kind+", and only a person is played", another)
	case u.Disabled:
		return refused(CodeForbidden, as+" is disabled in the sandbox", "set_user enables them again, or play another")
	}
	var came int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM fado_sandbox_members WHERE user = ?", u.ID).Scan(&came); err != nil {
		return Principal{}, storageErr("read who came from the server", err)
	}
	if came > 0 {
		return refused(CodeForbidden, neverPlayed(u.ID), another)
	}
	var entry int64
	played := Principal{ID: u.ID, Kind: u.Kind, Groups: u.Groups, System: u.System, Outside: u.Outside, Today: p.Today}
	err := s.saveLog(ctx, 1, func(ctx context.Context, w *logTo) error {
		if _, err := w.ExecContext(ctx, insertPlayed, s.now().Unix(), p.ID, p.Kind, p.For, u.ID, t.Command, t.Name, t.Class, t.ID, t.Table, t.User, t.Group); err != nil {
			return err
		}
		// The entry is the last row: one save of the log's writer runs at a
		// time.
		return w.conn.QueryRowContext(ctx, "SELECT MAX(seq) FROM fado_played").Scan(&entry)
	})
	if err != nil {
		return Principal{}, logErr("write who plays "+u.ID, err)
	}
	if entry > math.MaxUint32 {
		return Principal{}, storageErr("write who plays "+u.ID, errors.New("the log of who was played is full: make the sandbox again"))
	}
	played.played = uint32(entry)
	return played, nil
}

// neverPlayed says of a person of the server that they are.
func neverPlayed(id string) string {
	return id + " is a person of the server, and nobody plays one"
}

// notePlayed says on the events of a sandbox who played the person that
// made them.
func (s *Store) notePlayed(ctx context.Context, events []*Event) error {
	if s.sandboxOf == "" || len(events) == 0 {
		return nil
	}
	byID := map[string]*Event{}
	ids := []string{}
	for _, ev := range events {
		byID[ev.ID] = ev
		ids = append(ids, ev.ID)
	}
	text, _ := json.Marshal(ids)
	rows, err := s.db.QueryContext(ctx, "SELECT e.event_id, p.by_id FROM "+s.be.jsonEach("?", "i")+" JOIN fado_played_events e ON e.event_id = i.value JOIN fado_played p ON p.seq = e.played", string(text))
	if err != nil {
		return storageErr("read who played", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, by string
		if err := rows.Scan(&id, &by); err != nil {
			return storageErr("read who played", err)
		}
		byID[id].PlayedBy = by
	}
	if err := rows.Err(); err != nil {
		return storageErr("read who played", err)
	}
	return nil
}
