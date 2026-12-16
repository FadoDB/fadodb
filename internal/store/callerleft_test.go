package store

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A write whose caller leaves is one of two things, whenever the caller
// leaves: made, and then the caller is told so, or taken back whole, and
// then the caller is told that it failed. And the write of whoever comes
// next is taken. The tests here play a caller that leaves at every
// moment of a write and hold the store to that.
//
// What they guard against was found on a server in service. A page was
// loaded again while its `publish` ran: the commit was made, the caller
// was told that the command had been stopped and had written nothing,
// and the next event was sealed after the wrong one, so that the check
// of the log named it as changed for good. And a caller that left a
// moment earlier left the writer inside its transaction: every write
// after it was refused until the server was started again.

// leaver is the context of a caller that leaves at a look: it is gone
// the n-th time anybody asks whether it is still there, and from then
// on. A sweep over n ends the caller's wait at every place where the
// store and its driver look at the context of a command, the places a
// clock hits once in many thousand tries. The look at which it leaves
// lasts a moment. The driver watches the context of a statement from a
// goroutine of its own as well: when the look that ends the wait is the
// one the driver takes as the statement returns, that goroutine sees
// the caller gone within the moment, and the statement, which was made,
// is said to have failed.
type leaver struct {
	context.Context
	at    int64
	looks atomic.Int64
	gone  chan struct{}
	once  sync.Once
}

func leavesAt(n int64) *leaver {
	return &leaver{Context: context.Background(), at: n, gone: make(chan struct{})}
}

func (l *leaver) look() {
	if l.looks.Add(1) >= l.at {
		last := false
		l.once.Do(func() {
			close(l.gone)
			last = true
		})
		if last {
			time.Sleep(200 * time.Microsecond)
		}
	}
}

func (l *leaver) Done() <-chan struct{} {
	l.look()
	return l.gone
}

func (l *leaver) Err() error {
	l.look()
	if l.left() {
		return context.Canceled
	}
	return nil
}

func (l *leaver) left() bool {
	select {
	case <-l.gone:
		return true
	default:
		return false
	}
}

const parcel = `{"name": "Parcel", "title": "label",
  "variables": {"label": {"type": "text"}, "note": {"type": "text"}},
  "states": {"initial": "packed", "list": ["packed", "sent"]},
  "transitions": [{"name": "send", "from": "packed", "to": "sent"}]}`

const parcelSizes = `{"name": "Sizes", "columns": {"code": "text", "litres": "number"}, "key": ["code"]}`

// leaveStory is a store with parcels, and the writes a caller may leave.
type leaveStory struct {
	t *testing.T
	s *Store
	// made counts the parcels the story made, for their ids.
	made int
}

func newLeaveStory(t *testing.T) *leaveStory {
	t.Helper()
	s, _ := openStore(t, Options{})
	ctx := context.Background()
	if _, err := s.defineOpen(ctx, []byte(parcel), asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.defineOpenTable(ctx, []byte(parcelSizes), asSetup); err != nil {
		t.Fatal(err)
	}
	return &leaveStory{t: t, s: s}
}

// packed makes a parcel for somebody who stays, and answers its id.
func (st *leaveStory) packed() string {
	st.t.Helper()
	st.made++
	id := fmt.Sprintf("p%05d", st.made)
	if _, err := st.s.Create(context.Background(), "Parcel", Values{"label": id}, asSetup, WithID(id)); err != nil {
		st.t.Fatalf("a parcel of somebody who stays: %v", err)
	}
	return id
}

// parcelOf reads a parcel; nil when there is none.
func (st *leaveStory) parcelOf(id string) *Document {
	st.t.Helper()
	doc, err := st.s.Get(context.Background(), "Parcel", id, asSetup)
	if err != nil {
		if e, ok := err.(*Error); ok && e.Code == CodeUnknownDocument {
			return nil
		}
		st.t.Fatalf("read parcel %s: %v", id, err)
	}
	return doc
}

// aWrite is one write of a caller that may leave: do runs it under the
// caller's context, and made says afterwards how much of it the database
// holds, none, all, or a part.
type aWrite struct {
	name string
	// ready makes what the write needs, for somebody who stays.
	ready func(st *leaveStory) any
	do    func(ctx context.Context, st *leaveStory, on any) error
	made  func(st *leaveStory, on any) (none, all bool)
	// never is a write that keeps nothing: a preview.
	never bool
}

var writesOfALeaver = []aWrite{
	{name: "create",
		ready: func(st *leaveStory) any { st.made++; return fmt.Sprintf("p%05d", st.made) },
		do: func(ctx context.Context, st *leaveStory, on any) error {
			_, err := st.s.Create(ctx, "Parcel", Values{"label": on}, asSetup, WithID(on.(string)))
			return err
		},
		made: func(st *leaveStory, on any) (bool, bool) {
			there := st.parcelOf(on.(string)) != nil
			return !there, there
		}},
	{name: "set",
		ready: func(st *leaveStory) any { return st.packed() },
		do: func(ctx context.Context, st *leaveStory, on any) error {
			_, err := st.s.Set(ctx, "Parcel", on.(string), Values{"note": "fragile"}, asSetup)
			return err
		},
		made: func(st *leaveStory, on any) (bool, bool) {
			doc := st.parcelOf(on.(string))
			set := doc.Version == 2 && doc.Values["note"] == "fragile"
			return doc.Version == 1 && doc.Values["note"] == nil, set
		}},
	{name: "transition",
		ready: func(st *leaveStory) any { return st.packed() },
		do: func(ctx context.Context, st *leaveStory, on any) error {
			_, err := st.s.Transition(ctx, "Parcel", on.(string), "send", nil, asSetup)
			return err
		},
		made: func(st *leaveStory, on any) (bool, bool) {
			doc := st.parcelOf(on.(string))
			return doc.Version == 1 && doc.State == "packed", doc.Version == 2 && doc.State == "sent"
		}},
	{name: "preview", never: true,
		ready: func(st *leaveStory) any { return st.packed() },
		do: func(ctx context.Context, st *leaveStory, on any) error {
			_, err := st.s.Preview(ctx, "Parcel", on.(string), Values{"note": "fragile"}, "send", asSetup)
			return err
		},
		made: func(st *leaveStory, on any) (bool, bool) {
			doc := st.parcelOf(on.(string))
			return doc.Version == 1 && doc.State == "packed", false
		}},
	{name: "create_many",
		// A batch gives its documents their ids: they are known by their
		// labels.
		ready: func(st *leaveStory) any {
			labels := make([]string, 3)
			for i := range labels {
				st.made++
				labels[i] = fmt.Sprintf("batch %05d", st.made)
			}
			return labels
		},
		do: func(ctx context.Context, st *leaveStory, on any) error {
			docs := []Values{}
			for _, label := range on.([]string) {
				docs = append(docs, Values{"label": label})
			}
			_, err := st.s.CreateMany(ctx, "Parcel", docs, asSetup)
			return err
		},
		made: func(st *leaveStory, on any) (bool, bool) {
			c, e := st.s.class("Parcel")
			if e != nil {
				st.t.Fatal(e)
			}
			n := 0
			for _, label := range on.([]string) {
				var has int
				if err := st.s.db.QueryRowContext(context.Background(), "SELECT count(*) FROM "+quote(c.table)+` WHERE "label" = ?`, label).Scan(&has); err != nil {
					st.t.Fatalf("count the parcels labelled %s: %v", label, err)
				}
				n += has
			}
			return n == 0, n == 3
		}},
	{name: "transition_many",
		ready: func(st *leaveStory) any { return []string{st.packed(), st.packed(), st.packed()} },
		do: func(ctx context.Context, st *leaveStory, on any) error {
			_, err := st.s.TransitionMany(ctx, "Parcel", "send", on.([]string), nil, asSetup)
			return err
		},
		made: func(st *leaveStory, on any) (bool, bool) {
			n := 0
			for _, id := range on.([]string) {
				if st.parcelOf(id).State == "sent" {
					n++
				}
			}
			return n == 0, n == 3
		}},
	{name: "comment",
		ready: func(st *leaveStory) any { return st.packed() },
		do: func(ctx context.Context, st *leaveStory, on any) error {
			_, err := st.s.Comment(ctx, "Parcel", on.(string), "handle with care", asSetup)
			return err
		},
		made: func(st *leaveStory, on any) (bool, bool) {
			got, err := st.s.Comments(context.Background(), "Parcel", on.(string), asSetup)
			if err != nil {
				st.t.Fatalf("read the comments of %s: %v", on, err)
			}
			return len(got) == 0, len(got) == 1
		}},
	{name: "import_rows",
		ready: func(st *leaveStory) any { st.made++; return fmt.Sprintf("s%05d", st.made) },
		do: func(ctx context.Context, st *leaveStory, on any) error {
			_, err := st.s.ImportRows(ctx, "Sizes", []Values{{"code": on, "litres": 1}, {"code": on.(string) + "x", "litres": 2}}, asSetup)
			return err
		},
		made: func(st *leaveStory, on any) (bool, bool) {
			rows, err := st.s.TableRows(context.Background(), "Sizes", asSetup)
			if err != nil {
				st.t.Fatalf("read the sizes: %v", err)
			}
			n := 0
			for _, r := range rows {
				if r["code"] == on || r["code"] == on.(string)+"x" {
					n++
				}
			}
			return n == 0, n == 2
		}},
}

// after holds the store to what a write whose caller left must have
// left behind: what the caller was told is what the database holds, and
// the next write, of somebody who stays, is taken.
func (st *leaveStory) after(w aWrite, on any, told error, when string) {
	st.t.Helper()
	none, all := w.made(st, on)
	switch {
	case !none && !all:
		st.t.Fatalf("a %s whose caller left %s was made in part; the caller was told: %v", w.name, when, told)
	case w.never && !none:
		st.t.Fatalf("a %s whose caller left %s wrote; the caller was told: %v", w.name, when, told)
	case !w.never && told == nil && !all:
		st.t.Fatalf("a %s whose caller left %s was answered as made, and the database does not hold it", w.name, when)
	case told != nil && !none:
		st.t.Fatalf("a %s whose caller left %s was made, and the caller was told: %v", w.name, when, told)
	}
	st.made++
	id := fmt.Sprintf("p%05d", st.made)
	if _, err := st.s.Create(context.Background(), "Parcel", Values{"label": id}, asSetup, WithID(id)); err != nil {
		st.t.Fatalf("the write after a %s whose caller left %s (who was told: %v) was refused: %v", w.name, when, told, err)
	}
}

// sealed holds the log to its seals: no event was sealed after an event
// the writer had lost count of.
func (st *leaveStory) sealed() {
	st.t.Helper()
	check, err := st.s.CheckLog(context.Background(), asSetup)
	if err != nil {
		st.t.Fatal(err)
	}
	if len(check.Faults) > 0 {
		f := check.Faults[0]
		st.t.Fatalf("%d places of the log do not match their seals, the first: %s %s %s, version %d: %s", len(check.Faults), f.What, f.Class, f.ID, f.Version, f.Message)
	}
	if check.Sealed != check.Events || check.Events == 0 {
		st.t.Fatalf("the log holds %d events, %d of them sealed", check.Events, check.Sealed)
	}
}

// Each kind of write, with a caller that leaves at the first look
// anybody takes at its context, at the second, and so on until the
// write ends before its caller leaves.
func TestAWriteWhoseCallerLeavesAtEachLook(t *testing.T) {
	for _, w := range writesOfALeaver {
		t.Run(w.name, func(t *testing.T) {
			st := newLeaveStory(t)
			stopped, kept := 0, 0
			for n := int64(1); ; n++ {
				if n > 20000 {
					t.Fatalf("a %s is still looking at its caller after %d looks", w.name, n)
				}
				on := w.ready(st)
				who := leavesAt(n)
				told := w.do(who, st, on)
				st.after(w, on, told, fmt.Sprintf("at look %d", n))
				if told != nil {
					stopped++
				} else {
					kept++
				}
				if !who.left() {
					// The write ended before its caller left: every look
					// it takes has been the caller's last once.
					break
				}
			}
			if stopped == 0 {
				t.Errorf("no %s was stopped by its caller leaving: the sweep proves nothing", w.name)
			}
			if kept == 0 {
				t.Errorf("no %s ended: the sweep proves nothing", w.name)
			}
			st.sealed()
		})
	}
}

// Callers that leave by the clock, at moments spread over the time a
// write takes and a little past it, one by closing its request and the
// next because the time a server gives a command is up. A clock reaches
// the moments inside a statement that is under way, which no count of
// looks does.
func TestWritesWhoseCallersLeaveByTheClock(t *testing.T) {
	st := newLeaveStory(t)
	w := writesOfALeaver[0]
	// How long a write takes here, on this machine and with this build.
	const tries = 40
	began := time.Now()
	for range tries {
		on := w.ready(st)
		if err := w.do(context.Background(), st, on); err != nil {
			t.Fatal(err)
		}
	}
	span := time.Since(began) / tries * 3 / 2
	if span < 50*time.Microsecond {
		span = 50 * time.Microsecond
	}
	// Three thousand callers, or as many as five seconds take: on a
	// database that is a server each caller that leaves costs a trip.
	rounds, steps := 3000, 300
	if testing.Short() {
		rounds = 300
	}
	began = time.Now()
	for i := 0; i < rounds && time.Since(began) < 5*time.Second; i++ {
		on := w.ready(st)
		wait := span * time.Duration(i%steps) / time.Duration(steps)
		var told error
		if i%2 == 0 {
			ctx, leave := context.WithCancel(context.Background())
			timer := time.AfterFunc(wait, leave)
			told = w.do(ctx, st, on)
			timer.Stop()
			leave()
		} else {
			ctx, leave := context.WithTimeout(context.Background(), wait)
			told = w.do(ctx, st, on)
			leave()
		}
		st.after(w, on, told, "after "+wait.String())
	}
	st.sealed()
}
