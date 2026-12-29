package store

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The messages of the inlets (ADR-0126, item 3). A server keeps one row
// for every message one of its inlets was sent: when, the inlet, whether
// it was taken, ignored or refused, the code of a refusal, the document
// it made or changed, and how long it took. Never the body, a header or
// a secret. Rows older than the days kept go.

// DefaultInletKeepDays is how many days the messages of the inlets are
// kept when the program says nothing (the owner, 2026-12-17: "30 days").
const DefaultInletKeepDays = 30

// What became of a message.
const (
	MessageTaken   = "taken"
	MessageIgnored = "ignored"
	MessageRefused = "refused"
)

// inletLogDDL makes the table of the messages.
var inletLogDDL = []string{
	`CREATE TABLE IF NOT EXISTS fado_inlet_messages (seq INTEGER PRIMARY KEY AUTOINCREMENT, at INTEGER NOT NULL, inlet TEXT NOT NULL, status TEXT NOT NULL, code TEXT NOT NULL, document TEXT NOT NULL, took_ms INTEGER NOT NULL)`,
	`CREATE INDEX IF NOT EXISTS fado_inlet_messages_inlet ON fado_inlet_messages (inlet, at)`,
	`CREATE INDEX IF NOT EXISTS fado_inlet_messages_at ON fado_inlet_messages (at)`,
}

// InletMessage is one message an inlet was sent, as the door tells the
// store of it and inlet_messages answers it. At is in milliseconds since
// 1970; Document is "Class/id" of the document the message made or
// changed, when it did.
type InletMessage struct {
	Seq      int64  `json:"seq,omitempty"`
	At       int64  `json:"at"`
	Inlet    string `json:"inlet"`
	Status   string `json:"status"`
	Code     string `json:"code,omitempty"`
	Document string `json:"document,omitempty"`
	TookMs   int64  `json:"took_ms"`
}

// InletDay is how many messages came on one day, in the database's time
// zone, by what became of them.
type InletDay struct {
	Day     string `json:"day"`
	Taken   int    `json:"taken"`
	Ignored int    `json:"ignored"`
	Refused int    `json:"refused"`
}

// InletMessages is the answer of inlet_messages: the messages, newest
// first, and the counts by day of every message of the inlet since the
// moment asked, whatever became of it.
type InletMessages struct {
	Messages []InletMessage `json:"messages"`
	Days     []InletDay     `json:"days"`
}

// The messages wait in memory and are written together: a message is not
// held up by a write of its own. At most inletLogBatch wait before they
// are written at once, and at most inletLogPending: past that a message is
// counted as lost rather than held.
const (
	inletLogBatch   = 256
	inletLogPending = 4096
	inletLogEvery   = time.Second
	inletLogPrune   = time.Hour
)

// inletLog is the store's part of the messages of the inlets.
type inletLog struct {
	mu      sync.Mutex
	pending []InletMessage
	lost    int
	keep    time.Duration
	pruned  time.Time
	wake    chan struct{}
	stop    chan struct{}
	done    chan struct{}
	stopped sync.Once
	// flushing lets one write at a time take the pending messages.
	flushing sync.Mutex
}

// startInletLog starts the writer of the messages when the process takes
// messages from outside.
func (s *Store) startInletLog(keepDays int) {
	if keepDays <= 0 {
		keepDays = DefaultInletKeepDays
	}
	l := &inletLog{keep: time.Duration(keepDays) * 24 * time.Hour, wake: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{})}
	s.ilog = l
	if !s.inbound {
		close(l.done)
		return
	}
	go func() {
		defer close(l.done)
		tick := time.NewTicker(inletLogEvery)
		defer tick.Stop()
		for {
			select {
			case <-l.stop:
				s.flushInletLog(context.Background())
				return
			case <-tick.C:
			case <-l.wake:
			}
			s.flushInletLog(context.Background())
		}
	}()
}

// stopInletLog writes what waits and ends the writer; Close calls it
// while the database is still open.
func (s *Store) stopInletLog() {
	if s.ilog == nil {
		return
	}
	s.ilog.stopped.Do(func() { close(s.ilog.stop) })
	<-s.ilog.done
}

// NoteInletMessage tells the store what became of a message an inlet was
// sent (ADR-0126, item 3). A name that is no inlet of the database is
// kept nowhere: the messages kept are those of its inlets. It never
// blocks.
func (s *Store) NoteInletMessage(m InletMessage) {
	l := s.ilog
	if l == nil || !s.inbound {
		return
	}
	in := s.inletNamed(m.Inlet)
	if in == nil {
		return
	}
	m.Inlet, m.Seq = in.spec.Name, 0
	l.mu.Lock()
	if len(l.pending) >= inletLogPending {
		l.lost++
		l.mu.Unlock()
		return
	}
	l.pending = append(l.pending, m)
	full := len(l.pending) >= inletLogBatch
	l.mu.Unlock()
	if full {
		select {
		case l.wake <- struct{}{}:
		default:
		}
	}
}

// flushInletLog writes the messages that wait, in one transaction, and
// lets the rows older than the days kept go, at most once an hour.
func (s *Store) flushInletLog(ctx context.Context) {
	l := s.ilog
	if l == nil {
		return
	}
	l.flushing.Lock()
	defer l.flushing.Unlock()
	l.mu.Lock()
	batch := l.pending
	l.pending = nil
	now := s.now()
	prune := now.Sub(l.pruned) >= inletLogPrune
	l.mu.Unlock()
	if len(batch) == 0 && !prune {
		return
	}
	err := s.saveLog(ctx, len(batch), func(ctx context.Context, w *logTo) error {
		for _, m := range batch {
			if _, err := w.ExecContext(ctx, "INSERT INTO fado_inlet_messages (at, inlet, status, code, document, took_ms) VALUES (?, ?, ?, ?, ?, ?)",
				m.At, m.Inlet, m.Status, m.Code, m.Document, m.TookMs); err != nil {
				return storageErr("keep the messages of the inlets", err)
			}
		}
		if prune {
			if _, err := w.ExecContext(ctx, "DELETE FROM fado_inlet_messages WHERE at < ?", now.Add(-l.keep).UnixMilli()); err != nil {
				return storageErr("let the old messages of the inlets go", err)
			}
		}
		return nil
	})
	l.mu.Lock()
	defer l.mu.Unlock()
	if err != nil {
		// The store is closed or the write failed: the messages are
		// counted as lost, not tried for ever.
		l.lost += len(batch)
		return
	}
	if prune {
		l.pruned = now
	}
}

// InletMessages answers the messages an inlet was sent, newest first, and
// the counts by day, for a database administrator (ADR-0126, item 3).
// An empty inlet is every inlet; since, the first moment of a day in the
// database's time zone, is the start of the days kept when zero; status
// narrows the messages, not the counts; limit is 50 when zero and at
// most 1000.
func (s *Store) InletMessages(ctx context.Context, inlet string, since time.Time, status string, limit int, opts ...Option) (*InletMessages, error) {
	if _, e := s.keeper(ctx, opts, "read the messages of the inlets"); e != nil {
		return nil, e
	}
	if inlet != "" {
		in := s.inletNamed(inlet)
		if in == nil {
			e := errf(CodeUnknownInlet, "", "there is no inlet %q", inlet)
			e.Path = "/inlet"
			return nil, e
		}
		inlet = in.spec.Name
	}
	switch status {
	case "", MessageTaken, MessageIgnored, MessageRefused:
	default:
		return nil, &Error{Code: CodeNotInValues, Path: "/status", Message: "a status is taken, ignored or refused, not " + strconv.Quote(status)}
	}
	switch {
	case limit < 0:
		return nil, &Error{Code: CodeOutOfRange, Path: "/limit", Message: "a limit is from 1 to 1000"}
	case limit == 0:
		limit = 50
	case limit > 1000:
		limit = 1000
	}
	// What waits in memory is written first, so that the answer holds
	// every message the door has told of.
	s.flushInletLog(ctx)
	from := int64(0)
	if !since.IsZero() {
		from = since.UnixMilli()
	} else if s.ilog != nil {
		from = s.now().Add(-s.ilog.keep).UnixMilli()
	}
	where, args := []string{"at >= ?"}, []any{from}
	if inlet != "" {
		where, args = append(where, "inlet = ?"), append(args, inlet)
	}
	out := &InletMessages{Messages: []InletMessage{}, Days: []InletDay{}}
	listed, listArgs := append([]string(nil), where...), append([]any(nil), args...)
	if status != "" {
		listed, listArgs = append(listed, "status = ?"), append(listArgs, status)
	}
	rows, err := s.db.QueryContext(ctx, "SELECT seq, at, inlet, status, code, document, took_ms FROM fado_inlet_messages WHERE "+strings.Join(listed, " AND ")+" ORDER BY at DESC, seq DESC LIMIT ?", append(listArgs, limit)...)
	if err != nil {
		return nil, storageErr("read the messages of the inlets", err)
	}
	for rows.Next() {
		var m InletMessage
		if err := rows.Scan(&m.Seq, &m.At, &m.Inlet, &m.Status, &m.Code, &m.Document, &m.TookMs); err != nil {
			rows.Close()
			return nil, storageErr("read the messages of the inlets", err)
		}
		out.Messages = append(out.Messages, m)
	}
	if err := rows.Close(); err != nil {
		return nil, storageErr("read the messages of the inlets", err)
	}
	// The counts by day: the day is the database's, so the rows are read
	// as moments and counted here.
	counted, err := s.db.QueryContext(ctx, "SELECT at, status FROM fado_inlet_messages WHERE "+strings.Join(where, " AND ")+" ORDER BY at", args...)
	if err != nil {
		return nil, storageErr("count the messages of the inlets", err)
	}
	defer counted.Close()
	byDay := map[string]*InletDay{}
	for counted.Next() {
		var at int64
		var st string
		if err := counted.Scan(&at, &st); err != nil {
			return nil, storageErr("count the messages of the inlets", err)
		}
		day := time.UnixMilli(at).In(s.zone).Format(time.DateOnly)
		d := byDay[day]
		if d == nil {
			d = &InletDay{Day: day}
			byDay[day] = d
			out.Days = append(out.Days, InletDay{Day: day})
		}
		switch st {
		case MessageTaken:
			d.Taken++
		case MessageIgnored:
			d.Ignored++
		default:
			d.Refused++
		}
	}
	if err := counted.Err(); err != nil {
		return nil, storageErr("count the messages of the inlets", err)
	}
	for i := range out.Days {
		out.Days[i] = *byDay[out.Days[i].Day]
	}
	return out, nil
}
