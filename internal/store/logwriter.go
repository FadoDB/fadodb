package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// The log's writer (ADR-0139, items 4 to 6).
//
// Five logs hold entries that belong to no change: what was read past a
// rule and by SQL, what was refused, the sign-ins that were refused,
// what requests used, and the messages of the inlets. Each was written
// by the writer of the documents, in a transaction of its own. Where a
// commit waits for the disk, on Postgres and on a file made FULL, every
// such entry took a turn of the writer for as long as the disk takes,
// and a thousand entries a second left the documents next to none.
//
// So these entries are saved together. Whoever comes first saves, and
// takes along what others brought by the time its turn has come; who
// comes while a save runs waits for the next. Nobody waits for a clock,
// and nobody is answered before the entry is saved.
//
// On Postgres the log's writer has a connection of its own and a lock of
// its own, on the table fado_log_writer, and the documents go on beside
// it. A file of SQLite has one writer, so there it takes its turn with
// the documents, and saving together is what is gained.
//
// An entry that does belong to a change, a sign-in that was let through
// or a read past a rule inside a commit, is written with the change by
// the writer of the documents, which takes the log's lock for it
// (logsTurn): each log has one order, whoever writes it.

// logAtOnce is how many entries one save takes along before it leaves
// the rest to the next.
const logAtOnce = 1000

// logPatience is how long a save on Postgres may take in all before it
// is given up: the callers of a save wait for all of it, and a server
// that does not answer is not to hold them for good.
const logPatience = 30 * time.Second

// logWork is the entries of one caller, which are saved together or not
// at all. write may run twice: once with the entries of others and, when
// one of those could not be written, once more by itself.
type logWork struct {
	write   func(ctx context.Context, w *logTo) error
	entries int
	// turn is closed when the entries were dealt with, done, or when it
	// is their caller's turn to save. A caller that finds nobody saving
	// has none.
	turn chan struct{}
	done bool
	err  error
}

// logWriter is the store's part of the log's writer.
type logWriter struct {
	mu      sync.Mutex
	idle    *sync.Cond
	busy    bool // somebody saves, or was told that it is their turn
	closed  bool
	waiting []*logWork
	// group and to belong to whoever saves.
	group []*logWork
	to    logTo
	// parted are the tables that are kept in monthly parts, on Postgres
	// (logparts.go). month is the last month an entry was kept under, and
	// made the one up to which every log in parts has its parts.
	parted      []string
	month, made atomic.Int64
}

// logTo is where a save writes: the connection, and the statements
// prepared on it, each once, under its text.
type logTo struct {
	conn  *sql.Conn
	stmts map[string]*sql.Stmt
	// month is the month this save keeps its entries under, where a log is
	// in parts.
	month int
	// lastRefusal is the last entry of the log of refusals as this
	// transaction leaves it, known once an entry was written after it.
	lastRefusal struct {
		known bool
		seq   int64
		seal  [sealSize]byte
	}
}

// ExecContext runs a statement of a save, prepared the first time.
func (w *logTo) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	st := w.stmts[query]
	if st == nil {
		var err error
		if st, err = w.conn.PrepareContext(ctx, query); err != nil {
			return nil, err
		}
		if w.stmts == nil {
			w.stmts = map[string]*sql.Stmt{}
		}
		w.stmts[query] = st
	}
	return st.ExecContext(ctx, args...)
}

// release lets the statements go, before the connection they are on.
func (w *logTo) release() {
	for _, st := range w.stmts {
		st.Close()
	}
	w.stmts = nil
}

// saveLog saves the entries of one caller, how many they are and the
// function that writes them, and answers when they are saved. It is for
// entries that belong to no change; the caller holds neither the
// writer's lock nor a transaction.
func (s *Store) saveLog(ctx context.Context, entries int, write func(ctx context.Context, w *logTo) error) error {
	// Whoever left before the entries were given is told so, as by any
	// statement. Given, they are saved whether or not the caller waits.
	if err := ctx.Err(); err != nil {
		return err
	}
	l := &s.log
	one := &logWork{write: write, entries: entries}
	l.mu.Lock()
	switch {
	case l.closed:
		l.mu.Unlock()
		return errStoreClosed()
	case l.busy:
		one.turn = make(chan struct{})
		l.waiting = append(l.waiting, one)
		l.mu.Unlock()
		<-one.turn
		if one.done {
			return one.err
		}
	default:
		l.busy = true
		l.mu.Unlock()
	}
	defer l.pass()
	s.saveWaiting(one)
	return one.err
}

// pass gives the turn to the first who waits, or to nobody.
func (l *logWriter) pass() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		for i, w := range l.waiting {
			w.tell(errStoreClosed())
			l.waiting[i] = nil
		}
		l.waiting = l.waiting[:0]
	}
	if len(l.waiting) == 0 {
		l.busy = false
		l.idle.Broadcast()
		return
	}
	next := l.waiting[0]
	l.drop(1)
	close(next.turn)
}

// tell answers whoever waits for the entries.
func (w *logWork) tell(err error) {
	w.err, w.done = err, true
	if w.turn != nil {
		close(w.turn)
	}
}

// drop takes the first n out of those that wait.
func (l *logWriter) drop(n int) {
	rest := copy(l.waiting, l.waiting[n:])
	clear(l.waiting[rest:])
	l.waiting = l.waiting[:rest]
}

// take adds to the group what waits by now, up to logAtOnce entries.
func (l *logWriter) take() []*logWork {
	entries := 0
	for _, w := range l.group {
		entries += w.entries
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for n < len(l.waiting) && entries+l.waiting[n].entries <= logAtOnce {
		entries += l.waiting[n].entries
		l.group = append(l.group, l.waiting[n])
		n++
	}
	l.drop(n)
	return l.group
}

// saveWaiting saves the entries of the caller whose turn it is, and
// those that came meanwhile.
func (s *Store) saveWaiting(first *logWork) {
	l := &s.log
	l.group = append(l.group[:0], first)
	defer func() {
		// Whatever happened to this caller, nobody is left waiting.
		for _, w := range l.group {
			if w != first && !w.done {
				w.tell(errf(CodeStorage, "", "the save of the entry was given up"))
			}
		}
		clear(l.group)
	}()
	whole, err := s.saveOnce(nil)
	if err != nil && whole && len(l.group) > 1 {
		// One of them could not be written, and Postgres may say so only
		// at the COMMIT: each is saved by itself, so that nobody pays for
		// the entry of another. When the database itself fails, the rest
		// are told what the last was.
		for _, w := range l.group {
			if whole {
				whole, err = s.saveOnce(w)
			}
			l.told(w, first, err)
		}
		return
	}
	for _, w := range l.group {
		l.told(w, first, err)
	}
}

// told answers one of the group. The caller whose turn it is does not
// wait, and has no turn to be given.
func (l *logWriter) told(w, first *logWork, err error) {
	if w == first {
		w.err = err
		return
	}
	w.tell(err)
}

// saveOnce saves one caller's entries in a transaction of their own, or,
// given none, those of the group with what waits once the transaction
// has begun. whole says that the database stands: it took the entries,
// or took the transaction back.
func (s *Store) saveOnce(one *logWork) (whole bool, err error) {
	l := &s.log
	group := func() []*logWork {
		if one != nil {
			return []*logWork{one}
		}
		return l.take()
	}
	if !s.be.postgres {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.saveHeld(group()...)
	}
	ctx, cancel := context.WithTimeout(context.Background(), logPatience)
	defer cancel()
	begun := s.beginLog(ctx)
	works := group()
	if begun != nil {
		return false, begun
	}
	stands := true
	defer func() {
		// The one way past the end below is a fault in write: the next save
		// is not to find this one's transaction open.
		if stands {
			_, _ = l.to.conn.ExecContext(toItsEnd, "ROLLBACK")
		}
	}()
	l.to.lastRefusal.known = false
	for _, w := range works {
		if err = w.write(ctx, &l.to); err != nil {
			break
		}
	}
	if err == nil {
		_, err = l.to.conn.ExecContext(ctx, "COMMIT")
	}
	stands = false
	if err != nil {
		_, back := l.to.conn.ExecContext(toItsEnd, "ROLLBACK")
		return back == nil, err
	}
	s.hasParts(l.to.month)
	return true, nil
}

// saveHeld saves a group on SQLite, for a caller that holds the writer's
// lock and no transaction.
func (s *Store) saveHeld(group ...*logWork) (whole bool, err error) {
	if s.closed {
		return false, errStoreClosed()
	}
	if err := s.beginWriter(toItsEnd, "BEGIN IMMEDIATE"); err != nil {
		return false, err
	}
	stands := true
	defer func() {
		if stands {
			_ = s.rollbackWriter()
		}
	}()
	to := &s.log.to
	to.conn, to.lastRefusal.known = s.writer, false
	for _, w := range group {
		if err = w.write(toItsEnd, to); err != nil {
			break
		}
	}
	if err == nil {
		// The log of events did not grow, so no stream is woken.
		err = s.endQuietly(toItsEnd)
	}
	stands = false
	if err != nil {
		return s.rollbackWriter() == nil, err
	}
	return true, nil
}

// beginLog begins a transaction of the log's writer on Postgres, on a
// connection that is made for the first entry and made again when it was
// lost.
func (s *Store) beginLog(ctx context.Context) error {
	to := &s.log.to
	to.month = s.logMonth()
	begin := s.be.beginLog() + s.logTurn(to.month)
	if to.conn != nil {
		_, err := to.conn.ExecContext(ctx, begin)
		if err == nil {
			return s.beginMonth(ctx, to)
		}
		// The transaction may have begun all the same, when the lock was
		// not got.
		_, _ = to.conn.ExecContext(toItsEnd, "ROLLBACK")
		if !lost(to.conn) {
			return err
		}
		s.log.to.close()
	}
	if err := s.connectLog(ctx); err != nil {
		return err
	}
	if _, err := to.conn.ExecContext(ctx, begin); err != nil {
		_, _ = to.conn.ExecContext(toItsEnd, "ROLLBACK")
		return err
	}
	return s.beginMonth(ctx, to)
}

// beginMonth makes the parts of the month a save has begun in, when a log
// is in parts and they are not there.
func (s *Store) beginMonth(ctx context.Context, to *logTo) error {
	err := s.needParts(ctx, to.conn, to.month)
	if err != nil {
		_, _ = to.conn.ExecContext(toItsEnd, "ROLLBACK")
	}
	return err
}

// connectLog makes the connection of the log's writer on Postgres. The
// entries of a save travel with its COMMIT, as the writes of a commit do
// (ADR-0104, item 46), and it waits for the disk when those do.
func (s *Store) connectLog(ctx context.Context) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	if err = gather(ctx, conn); err == nil && s.synchronous == "NORMAL" {
		_, err = conn.ExecContext(ctx, "SET synchronous_commit = off")
	}
	if err != nil {
		conn.Close()
		return err
	}
	s.log.to.conn = conn
	return nil
}

// close lets the connection of the log's writer on Postgres go.
func (w *logTo) close() {
	w.release()
	if w.conn != nil {
		w.conn.Close()
		w.conn = nil
	}
}

// gather has a connection to Postgres keep the writes of a transaction
// and send them together.
func gather(ctx context.Context, conn *sql.Conn) error {
	return conn.Raw(func(dc any) error {
		if g, ok := dc.(interface{ Gather(context.Context) error }); ok {
			return g.Gather(ctx)
		}
		return nil
	})
}

// lost says that a connection is there no more.
func lost(conn *sql.Conn) bool {
	err := conn.Raw(func(dc any) error {
		if v, ok := dc.(driver.Validator); ok && !v.IsValid() {
			return driver.ErrBadConn
		}
		return nil
	})
	return errors.Is(err, driver.ErrBadConn) || errors.Is(err, sql.ErrConnDone)
}

// logsTurn is asked by a change that writes an entry into one of the
// logs of the log's writer, in the transaction of the change and before
// the entry: a sign-in that is let through, or a read past a rule inside
// a commit. On Postgres it takes the log's lock, which goes with the
// transaction, so that the entries of a log are in the order they were
// saved in. The log's writer never takes the lock of the documents, so
// neither can wait for the other for good. On SQLite the change has the
// file's one writer, and with it the turn.
func (s *Store) logsTurn(ctx context.Context) error {
	if !s.be.postgres {
		return nil
	}
	month := s.logMonth()
	if _, err := s.writer.ExecContext(ctx, s.be.lockLog()+s.logTurn(month)); err != nil {
		return err
	}
	return s.needParts(ctx, s.writer, month)
}

// startLog readies the log's writer.
func (s *Store) startLog() { s.log.idle = sync.NewCond(&s.log.mu) }

// stopLog waits for the save that runs, refuses every later one, and
// lets the statements go, and on Postgres the connection. Close calls it
// when the store is closed to its callers and the database still open.
func (s *Store) stopLog() {
	l := &s.log
	l.mu.Lock()
	l.closed = true
	for l.busy {
		l.idle.Wait()
	}
	l.mu.Unlock()
	if s.be.postgres {
		l.to.close()
		return
	}
	// The connection is the writer's, which the store closes itself.
	l.to.release()
}

func errStoreClosed() error { return errf(CodeClosed, "", "the store is closed") }

// logErr is the error of a save as its caller is told it: what the store
// says of itself stays as it is, and what the database says is told with
// what was being done.
func logErr(what string, err error) error {
	var e *Error
	if errors.As(err, &e) {
		return err
	}
	return storageErr(what, err)
}
