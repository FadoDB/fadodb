package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/webauthn/webauthntest"
)

// tomek runs the database of these tests, and payer is an agent in it.
var (
	refusedAdmin = Principal{ID: "tomek", Kind: ActorPerson, System: []string{GroupAdministrators}}
	refusedAgent = Principal{ID: "payer", Kind: ActorAgent}
)

func refusalsOf(t testing.TB, s *Store, f RefusalsFilter) []Refusal {
	t.Helper()
	out, err := s.Refusals(context.Background(), f, As(refusedAdmin))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func guardRefused() error { return errf(CodeGuardFalse, "", "the guard of pay is not TRUE") }

// tryPay is a refused payment, with an account that differs when another
// is given.
func tryPay(t testing.TB, s *Store, who Principal, id, account string) {
	t.Helper()
	tried := Tried{Command: "transition", Change: true, Name: "pay", Class: "Payment", ID: id, Values: Values{"account": account}}
	if err := s.KeepRefusal(context.Background(), who, tried, guardRefused()); err != nil {
		t.Fatal(err)
	}
}

// The same refusal within a minute is counted, and a second entry says
// how many times it came again (ADR-0136, item 11).
func TestTheSameRefusalIsCounted(t *testing.T) {
	now := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	clock := &still{now: now}
	s, path := openStore(t, Options{Now: clock.Now})
	for i := 0; i < 5; i++ {
		clock.set(now.Add(time.Duration(i) * time.Second))
		tryPay(t, s, refusedAgent, "P-1", "PL61")
	}
	tryPay(t, s, refusedAgent, "P-1", "PL62") // another value
	tryPay(t, s, refusedAgent, "P-2", "PL61") // another document
	got := refusalsOf(t, s, RefusalsFilter{})
	if len(got) != 3 || got[0].Times != 0 || got[0].Seq != 1 || got[2].ID != "P-2" {
		t.Fatalf("within the minute: %s", dump(got))
	}
	clock.set(now.Add(61 * time.Second))
	got = refusalsOf(t, s, RefusalsFilter{After: 3})
	if len(got) != 1 || got[0].Of != 1 || got[0].Times != 4 || got[0].At != now.Unix()+4 || got[0].ID != "P-1" || got[0].Command != "transition" || got[0].Variables != nil {
		t.Fatalf("after the minute: %s", dump(got))
	}
	// The next minute begins with an entry of its own, and what is
	// counted when the database is closed is written then.
	tryPay(t, s, refusedAgent, "P-1", "PL61")
	tryPay(t, s, refusedAgent, "P-1", "PL61")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path, Options{Now: clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	got = refusalsOf(t, s, RefusalsFilter{After: 4})
	if len(got) != 2 || got[0].Times != 0 || got[1].Of != got[0].Seq || got[1].Times != 1 {
		t.Fatalf("after the database was closed and opened: %s", dump(got))
	}
}

// Past sixty entries in a minute the rest of a caller's refusals are
// counted by their code, and nobody else's are.
func TestACallerInALoopFillsNoDisk(t *testing.T) {
	now := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	clock := &still{now: now}
	s, _ := openStore(t, Options{Now: clock.Now})
	for i := 0; i < 500; i++ {
		tryPay(t, s, refusedAgent, fmt.Sprint("P-", i), "PL61")
	}
	_ = s.KeepRefusal(context.Background(), refusedAgent, Tried{Command: "get", Class: "Payment", ID: "P-1"}, noDocumentNamed("P-1"))
	tryPay(t, s, acmeJan, "P-1", "PL61")
	if got := refusalsOf(t, s, RefusalsFilter{By: "payer"}); len(got) != 60 {
		t.Fatalf("%d entries within the minute, want 60", len(got))
	}
	if got := refusalsOf(t, s, RefusalsFilter{By: "jan"}); len(got) != 1 {
		t.Fatalf("Jan's refusal was not kept: %s", dump(got))
	}
	clock.set(now.Add(time.Minute))
	got := refusalsOf(t, s, RefusalsFilter{By: "payer", After: 61})
	counts := map[string]int64{}
	for _, r := range got {
		if r.Command != "" || r.Of != 0 || r.Kind != ActorAgent {
			t.Errorf("the entry that counts a code: %s", dump(r))
		}
		counts[r.Code] = r.Times
	}
	if !reflect.DeepEqual(counts, map[string]int64{CodeGuardFalse: 440, CodeUnknownDocument: 1}) {
		t.Fatalf("the rest was counted as %v", counts)
	}
	tryPay(t, s, refusedAgent, "P-499", "PL61")
	if got := refusalsOf(t, s, RefusalsFilter{By: "payer", After: 63}); len(got) != 1 {
		t.Fatalf("the next minute: %s", dump(got))
	}
}

// batchPayments is a database with payments P-0, P-1, ... that nobody may
// pay: their account is not the approved one.
func batchPayments(t *testing.T, clock *still, n int) (*Store, []string) {
	t.Helper()
	s, _ := openStore(t, Options{Now: clock.Now})
	ctx := context.Background()
	if _, err := s.DefineClass(ctx, []byte(`{"name": "Payment", "variables": {"account": {"type": "text"}, "approved_account": {"type": "text"}, "note": {"type": "text"}},
		"states": {"initial": "matched", "list": ["matched", "paid"]},
		"transitions": [{"name": "pay", "from": "matched", "to": "paid", "guard": "account = approved_account"}],
		"access": {"read": "INGROUP(\"payables\")", "create": "TRUE", "update": "TRUE", "delete": "FALSE", "transition": {"pay": "TRUE"}}}`), asSetup); err != nil {
		t.Fatal(err)
	}
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprint("P-", i)
		if _, err := s.Create(ctx, "Payment", Values{"account": "PL61", "approved_account": "PL27"}, WithID(ids[i]), As(payables)); err != nil {
			t.Fatal(err)
		}
	}
	return s, ids
}

// payables is the agent of these tests with the right to read payments.
var payables = Principal{ID: "payer", Kind: ActorAgent, Groups: []string{"payables"}}

// payMany pays the documents in one batch and keeps what was refused, as
// the command does.
func payMany(t testing.TB, s *Store, who Principal, ids []string, values Values) int {
	t.Helper()
	ctx := context.Background()
	moves, err := s.TransitionMany(ctx, "Payment", "pay", ids, values, As(who))
	if err != nil {
		t.Fatal(err)
	}
	refused, missing := s.KeepMoves(ctx, who, Tried{Command: "transition_many", Change: true, Name: "pay", Class: "Payment", Values: values}, moves)
	if missing != nil {
		t.Fatal(missing)
	}
	return refused
}

// Every document of a batch that is refused has an entry of its own,
// however many they are and whatever else its caller was refused in the
// minute; and the batch takes no entry from its caller (items 1 and 11).
func TestEveryDocumentOfABatchHasItsEntry(t *testing.T) {
	now := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	clock := &still{now: now}
	const documents = 2*refusalsAtOnce + 345
	s, ids := batchPayments(t, clock, documents)
	if n := payMany(t, s, payables, ids, nil); n != documents {
		t.Fatalf("%d were refused", n)
	}
	each := func(got []Refusal) {
		t.Helper()
		seen := map[string]bool{}
		for i, r := range got {
			if r.Code != CodeGuardFalse || r.Command != "transition_many" || r.Name != "pay" || r.Path != "/transitions/pay/guard" || r.Version != 1 || r.State != "matched" || r.Times != 0 || r.ID != ids[i] {
				t.Fatalf("entry %d: %s", i, dump(r))
			}
			seen[r.ID] = true
		}
		if len(got) != documents || len(seen) != documents {
			t.Fatalf("%d entries for %d documents of %d", len(got), len(seen), documents)
		}
	}
	each(refusalsOf(t, s, RefusalsFilter{Limit: MaxRefusals}))

	// The entries of the caller's minute are all still there.
	for i := range 100 {
		tryPay(t, s, payables, fmt.Sprint("P-", i), "PL61")
	}
	if got := refusalsOf(t, s, RefusalsFilter{After: documents}); len(got) != maxRefusalsAMinute {
		t.Fatalf("%d entries of commands of their own, want %d", len(got), maxRefusalsAMinute)
	}
	// With none left, a batch still has an entry for each document: here
	// one that was refused as a whole, and with other values.
	refusal := errf(CodeForbidden, "", "no")
	moves := make([]MoveOutcome, 200)
	for i := range moves {
		moves[i] = MoveOutcome{ID: ids[i], Refusal: refusal}
	}
	if n, err := s.KeepMoves(context.Background(), payables, Tried{Command: "transition_many", Change: true, Name: "pay", Class: "payment"}, moves); n != 200 || err != nil {
		t.Fatal(n, err)
	}
	if got := refusalsOf(t, s, RefusalsFilter{Codes: []string{CodeForbidden}}); len(got) != 200 || got[199].ID != "P-199" || got[199].Class != "Payment" || got[199].Version != 1 {
		t.Fatalf("the batch refused as a whole: %d entries", len(got))
	}

	// The same batch again within the minute is counted, document by
	// document.
	last := refusalsOf(t, s, RefusalsFilter{Limit: MaxRefusals})
	payMany(t, s, payables, ids, nil)
	clock.set(now.Add(time.Minute))
	got := refusalsOf(t, s, RefusalsFilter{Command: "transition_many", After: last[len(last)-1].Seq, Limit: MaxRefusals})
	again := map[int64]bool{}
	for _, r := range got {
		if r.Times != 1 || r.Of < 1 || r.Of > documents || r.ID != ids[r.Of-1] {
			t.Fatalf("the count of a document: %s", dump(r))
		}
		again[r.Of] = true
	}
	if len(got) != documents || len(again) != documents {
		t.Fatalf("%d counts for %d entries, want %d", len(got), len(again), documents)
	}
	if faults, err := s.CheckLog(context.Background(), As(refusedAdmin)); err != nil || len(faults.Faults) > 0 {
		t.Fatalf("the seals: %v, %s", err, dump(faults))
	}
}

// The store remembers so many refusals and no more. Past that a document
// of a batch has its entry all the same, and what was remembered is
// counted.
func TestTheRefusalsCountedAreBounded(t *testing.T) {
	was := maxCounted
	maxCounted = 100
	t.Cleanup(func() { maxCounted = was })
	now := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	clock := &still{now: now}
	s, ids := batchPayments(t, clock, 150)
	payMany(t, s, payables, ids, nil)
	if n, m := len(s.refusing.same), len(s.refusing.minutes); n != 100 || m != 100 {
		t.Fatalf("%d refusals and %d minutes are remembered, want 100", n, m)
	}
	payMany(t, s, payables, ids, nil)
	got := refusalsOf(t, s, RefusalsFilter{})
	each := map[string]int{}
	for _, r := range got {
		each[r.ID]++
	}
	if len(got) != 200 || len(each) != 150 || each["P-99"] != 1 || each["P-100"] != 2 {
		t.Fatalf("%d entries of %d documents", len(got), len(each))
	}
	// A command of its own is counted all the same.
	for range 3 {
		tryPay(t, s, payables, "P-1", "PL61")
	}
	if got = refusalsOf(t, s, RefusalsFilter{After: 200}); len(got) != 1 {
		t.Fatalf("a command of its own left %d entries", len(got))
	}
	clock.set(now.Add(time.Minute))
	if got = refusalsOf(t, s, RefusalsFilter{After: 201}); len(got) != 101 {
		t.Fatalf("%d counts", len(got))
	}
	if n, m := len(s.refusing.same), len(s.refusing.minutes); n != 0 || m != 0 {
		t.Fatalf("%d refusals and %d minutes are remembered after the minute", n, m)
	}
}

// An id no document has is no document: ids somebody makes up are kept as
// any other refusal, sixty a minute. A document that is there and that
// the caller may not see is one, and has its entry.
func TestIDsSomebodyMakesUpFillNoDisk(t *testing.T) {
	now := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	clock := &still{now: now}
	s, ids := batchPayments(t, clock, 100)
	named := append([]string{}, ids...)
	for i := range 500 {
		named = append(named, fmt.Sprint("NONE-", i))
	}
	if n := payMany(t, s, refusedAgent, named, nil); n != 600 {
		t.Fatalf("%d were refused", n)
	}
	got := refusalsOf(t, s, RefusalsFilter{})
	hidden, none := 0, 0
	for _, r := range got {
		if r.Code != CodeUnknownDocument {
			t.Fatalf("refused with %s", dump(r))
		}
		if r.Hidden {
			hidden++
		} else {
			none++
		}
	}
	if hidden != 100 || none != maxRefusalsAMinute {
		t.Fatalf("%d entries of documents and %d of made-up ids, want 100 and %d", hidden, none, maxRefusalsAMinute)
	}
	clock.set(now.Add(time.Minute))
	if got = refusalsOf(t, s, RefusalsFilter{After: got[len(got)-1].Seq}); len(got) != 1 || got[0].Times != 440 || got[0].ID != "" || got[0].Code != CodeUnknownDocument {
		t.Fatalf("the rest was counted as %s", dump(got))
	}
}

// A caller that tries one document again and again, in batches and with
// other values each time, has sixty entries on it in a minute. The rest
// is counted by code, and the count names the document, so whoever may
// read it is shown it.
func TestABatchInALoopFillsNoDisk(t *testing.T) {
	now := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	clock := &still{now: now}
	s, ids := batchPayments(t, clock, 2)
	for i := range 200 {
		payMany(t, s, payables, ids, Values{"note": fmt.Sprint("try ", i)})
	}
	read := func(after int64) []Refusal {
		t.Helper()
		got, err := s.Refusals(context.Background(), RefusalsFilter{Class: "Payment", ID: "P-1", After: after}, As(payables))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := read(0)
	if len(got) != maxRefusalsAMinute {
		t.Fatalf("%d entries of one document within the minute, want %d", len(got), maxRefusalsAMinute)
	}
	clock.set(now.Add(time.Minute))
	got = read(got[len(got)-1].Seq)
	if len(got) != 1 || got[0].Times != 140 || got[0].Of != 0 || got[0].Code != CodeGuardFalse || got[0].By != "payer" || got[0].Kind != ActorAgent || got[0].Command != "transition_many" {
		t.Fatalf("the rest was counted as %s", dump(got))
	}
	payMany(t, s, payables, ids, Values{"note": "a minute later"})
	if got = read(got[0].Seq); len(got) != 1 || got[0].Times != 0 {
		t.Fatalf("the next minute: %s", dump(got))
	}
}

// An entry is bounded whatever a caller sends: what does not fit is left
// out whole and named, and so many names of it (ADR-0136, item 7).
func TestAnEntryIsBounded(t *testing.T) {
	s, _ := openStore(t, Options{})
	ctx := context.Background()
	long := strings.Repeat("x", 300)
	groups, few := make([]string, 5000), []string{"payables"}
	values, rows := Values{"account": "PL61"}, make([]Values, 5000)
	for i := range groups {
		groups[i] = fmt.Sprintf("group-%d", i)
		values[fmt.Sprintf("v%d-%s", i, long)] = long
		rows[i] = Values{"supplier": long, "account": "PL61"}
	}
	refused := func(tried Tried) {
		t.Helper()
		if err := s.KeepRefusal(ctx, refusedAgent, tried, errf(CodeForbidden, "", "no")); err != nil {
			t.Fatal(err)
		}
	}
	refused(Tried{Command: "create_user", Change: true, User: long + long + long, Groups: &groups, System: &few})
	refused(Tried{Command: "set", Change: true, Class: "Payment", ID: strings.Repeat("9", 5000), Values: values, Name: long + long})
	refused(Tried{Command: "import_rows", Change: true, Table: "Suppliers", Rows: rows})
	refused(Tried{Command: "set", Change: true, Class: "Payment", ID: "P-1", Variables: groups})
	var most int
	if err := s.db.QueryRow("SELECT max(length(tried) + length(coalesce(name, '')) + length(coalesce(doc_id, '')) + length(coalesce(user_id, ''))) FROM fado_refusals").Scan(&most); err != nil || most > 7000 {
		t.Errorf("the longest entry is %d bytes: %v", most, err)
	}
	got := refusalsOf(t, s, RefusalsFilter{})
	if len(got) != 4 {
		t.Fatalf("%d entries", len(got))
	}
	if g := got[0]; g.Groups != nil || g.SystemGroups == nil || !reflect.DeepEqual(g.LeftOut, []string{"groups"}) {
		t.Errorf("too many groups: %+v", g)
	}
	if g := got[1]; !reflect.DeepEqual(g.Variables[:1], []string{"account"}) || len(g.LeftOut) == 0 || len(g.LeftOut) > 5 {
		t.Errorf("too many values: %v, left out %d", g.Variables, len(g.LeftOut))
	}
	if g := got[2]; g.RowCount != 5000 || len(g.Variables) != 2 || !reflect.DeepEqual(g.LeftOut, []string{"supplier", "account"}) {
		t.Errorf("too many rows: %d, of %v, left out %v", g.RowCount, g.Variables, g.LeftOut)
	}
	if g := got[3]; g.Variables != nil || !reflect.DeepEqual(g.LeftOut, []string{"variables"}) {
		t.Errorf("too many names: %+v", g)
	}
}

func noDocumentNamed(id string) error {
	return errf(CodeUnknownDocument, "", "no document %s of class Payment", id)
}

// Each entry is sealed after the one before, and the check of the log
// says which was changed, and where one was taken out (item 12).
func TestTheRefusalsAreSealed(t *testing.T) {
	onSQLite(t)
	s, path := openStore(t, Options{})
	for i := 0; i < 6; i++ {
		tryPay(t, s, refusedAgent, fmt.Sprint("P-", i), "PL61")
	}
	check := func() *LogCheck {
		t.Helper()
		c, err := s.CheckLog(context.Background(), As(refusedAdmin))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if c := check(); c.Refusals != 6 || len(c.Faults) != 0 {
		t.Fatalf("the log as it was written: %s", dump(c))
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	do := func(text string) {
		t.Helper()
		if _, err := db.Exec(text); err != nil {
			t.Fatal(err)
		}
	}
	takeGuardOff(t, db)
	do(`UPDATE fado_refusals SET tried = replace(tried, 'PL61', 'PL62') WHERE seq = 2`)
	if c := check(); len(c.Faults) != 1 || c.Faults[0].Refusal != 2 || c.Faults[0].What != FaultChanged || c.Faults[0].ID != "P-1" {
		t.Fatalf("a value was changed: %s", dump(c.Faults))
	}
	do(`UPDATE fado_refusals SET tried = replace(tried, 'PL62', 'PL61') WHERE seq = 2`)
	do(`CREATE TABLE taken AS SELECT * FROM fado_refusals WHERE seq = 4`)
	do(`DELETE FROM fado_refusals WHERE seq = 4`)
	if c := check(); len(c.Faults) != 1 || c.Faults[0].Refusal != 5 {
		t.Fatalf("an entry was taken out: %s", dump(c.Faults))
	}
	do(`INSERT INTO fado_refusals SELECT * FROM taken`)
	do(`DROP TABLE taken`)
	if c := check(); len(c.Faults) != 0 {
		t.Fatalf("the log as it was again: %s", dump(c.Faults))
	}
}

// A refusal whose entry cannot be written is a refusal all the same, and
// says that its entry is missing (item 10).
func TestAnEntryThatCannotBeWritten(t *testing.T) {
	onSQLite(t)
	s, _ := openStore(t, Options{})
	ctx := context.Background()
	if _, err := s.db.ExecContext(ctx, `ALTER TABLE fado_refusals RENAME TO away`); err != nil {
		t.Fatal(err)
	}
	err := guardRefused()
	missing := s.KeepRefusal(ctx, refusedAgent, Tried{Command: "transition", Class: "Payment", ID: "P-1"}, err)
	if missing == nil || EntryMissing(err) != missing || !strings.Contains(missing.Error(), "log of refusals") {
		t.Errorf("the entry that is missing: %v, and the refusal says %v", missing, EntryMissing(err))
	}
	if _, err := s.db.ExecContext(ctx, `ALTER TABLE away RENAME TO fado_refusals`); err != nil {
		t.Fatal(err)
	}
	// It was not counted as written: the next one is.
	err = guardRefused()
	if missing := s.KeepRefusal(ctx, refusedAgent, Tried{Command: "transition", Class: "Payment", ID: "P-1"}, err); missing != nil || EntryMissing(err) != nil {
		t.Errorf("the next one: %v", missing)
	}
	if got := refusalsOf(t, s, RefusalsFilter{}); len(got) != 1 {
		t.Errorf("the log has %s", dump(got))
	}
}

// A key that no longer holds names its user, and so does the pass of an
// agent whose leave ended; the caller hears the words of any unknown key
// (item 3).
func TestAKeyThatNoLongerHoldsNamesItsUser(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	clock := &still{now: now}
	s := openUsers(t, filepath.Join(t.TempDir(), "acme.fado"), clock)
	oauthPeople(t, s)
	if _, err := s.CreateUser(ctx, User{ID: "payer", Kind: ActorAgent}, olga); err != nil {
		t.Fatal(err)
	}
	keys := map[string]*UserKey{}
	for _, label := range []string{"holds", "revoked", "ended", "other"} {
		expires := ""
		if label == "ended" {
			expires = "2026-12-30"
		}
		k, err := s.CreateKey(ctx, "payer", label, expires, olga)
		if err != nil {
			t.Fatal(err)
		}
		keys[label] = k
	}
	if err := s.RevokeKey(ctx, keys["revoked"].ID, olga); err != nil {
		t.Fatal(err)
	}
	passes := connect(t, s, claude, annUser, 0)
	gone := func(credential string) {
		t.Helper()
		if err := s.KeepGone(ctx, "transition", credential); err != nil {
			t.Fatal(err)
		}
	}
	nobody := strings.Replace(keys["revoked"].Secret, keys["revoked"].ID, "0000000000", 1)
	wrong := keys["revoked"].Secret[:len(keys["revoked"].Secret)-4] + "AAAA"
	for _, credential := range []string{keys["holds"].Secret, keys["ended"].Secret, passes.Pass, nobody, wrong, "", "Bearer", PassPrefix + "nonsense"} {
		gone(credential)
	}
	if got := refusalsOf(t, s, RefusalsFilter{}); len(got) != 0 {
		t.Fatalf("keys that hold, and keys nobody knows, left %s", dump(got))
	}
	gone(keys["revoked"].Secret)
	gone(keys["revoked"].Secret)
	grants, err := s.Grants(ctx, "ann", olga)
	if err != nil || len(grants) != 1 {
		t.Fatalf("%v %s", err, dump(grants))
	}
	if err := s.EndGrant(ctx, grants[0].ID, olga); err != nil {
		t.Fatal(err)
	}
	gone(passes.Pass)
	clock.set(now.AddDate(0, 0, 3))
	gone(keys["ended"].Secret)
	off := true
	if _, err := s.SetUser(ctx, "payer", UserEdit{Disabled: &off}, olga); err != nil {
		t.Fatal(err)
	}
	gone(keys["other"].Secret)
	got := refusalsOf(t, s, RefusalsFilter{})
	want := []string{
		"payer agent  " + keys["revoked"].ID + "  0",
		"ann~claude.ai agent ann  " + grants[0].ID + " 0",
		"payer agent  " + keys["revoked"].ID + "  1",
		"payer agent  " + keys["ended"].ID + "  0",
		"payer agent  " + keys["other"].ID + "  0",
	}
	var lines []string
	for _, r := range got {
		lines = append(lines, fmt.Sprintf("%s %s %s %s %s %d", r.By, r.Kind, r.For, r.Key, r.Grant, r.Times))
		if r.Code != "unauthenticated" || r.Command != "transition" {
			t.Errorf("the entry of a key that is gone: %s", dump(r))
		}
	}
	if !sameEntries(lines, want) {
		t.Errorf("the entries are\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

// sameEntries reports whether two lists have the same lines, in any order:
// what was counted is written when somebody asks.
func sameEntries(a, b []string) bool {
	count := map[string]int{}
	for _, l := range a {
		count[l]++
	}
	for _, l := range b {
		count[l]--
	}
	for _, n := range count {
		if n != 0 {
			return false
		}
	}
	return true
}

// The tries made while a user or an address waits are one entry of the
// log of sign-ins, and a wrong key of an agent or a service is one (item
// 4).
func TestTheLogOfSignInsKeepsTheTriesOfAWait(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	clock := &still{now: now}
	s := openUsers(t, filepath.Join(t.TempDir(), "acme.fado"), clock)
	for _, u := range []User{{ID: "olga", Kind: ActorPerson, System: []string{GroupAdministrators}}, {ID: "ann", Kind: ActorPerson}, {ID: "payer", Kind: ActorAgent}} {
		if _, err := s.CreateUser(ctx, u, machine); err != nil {
			t.Fatal(err)
		}
	}
	// Ann's passkey, and a copy of it that signs wrongly, as a guess at
	// it would.
	inv, err := s.CreateInvitation(ctx, "ann", machine)
	if err != nil {
		t.Fatal(err)
	}
	phone := webauthntest.New(webauthntest.ES256)
	invited(t, s, inv.Token, phone, "Ann's phone")
	guess := *phone
	guess.BreakSignature = true
	for i := 0; i < 5; i++ {
		_, err := signIn(s, &guess, "10.0.0.9")
		refusedWith(t, "a guess", err, CodeSignInRefused)
	}
	for _, from := range []string{"10.0.0.9", "10.0.0.9", "10.0.0.8"} {
		_, err := signIn(s, &guess, from)
		refusedWith(t, "a guess while she waits", err, CodeTooManyAttempts)
	}
	list := func() []SignInEntry {
		t.Helper()
		out, err := s.SignIns(ctx, SignInFilter{}, olga)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	// Her invitation's sign-in, and the five guesses.
	if got := list(); len(got) != 6 || got[5].Tries != 0 {
		t.Fatalf("while the wait goes on: %s", dump(got))
	}
	clock.set(now.Add(3 * time.Second))
	got := list()
	if len(got) != 7 || got[6].User != "ann" || got[6].Way != WayPasskey || got[6].OK || got[6].Tries != 3 || got[6].Address != "" || got[6].At != now.Unix() {
		t.Fatalf("after the wait: %s", dump(got))
	}
	for i := 0; i < 4; i++ {
		if err := s.KeepWrongKey(ctx, "payer", "10.0.0.7"); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"ann", "nobody"} {
		if err := s.KeepWrongKey(ctx, id, "10.0.0.7"); err != nil {
			t.Fatal(err)
		}
	}
	if got = list(); len(got) != 8 || got[7].User != "payer" || got[7].Way != WayKey || got[7].OK || got[7].Tries != 0 || got[7].Address != "10.0.0.7" {
		t.Fatalf("the wrong key: %s", dump(got))
	}
	clock.set(now.Add(2 * time.Minute))
	if got = list(); len(got) != 9 || got[8].Way != WayKey || got[8].Tries != 3 {
		t.Fatalf("the wrong keys of the minute after it: %s", dump(got))
	}
	// A sign-in is kept in its own log, and not in this one too.
	if got := refusalsOf(t, s, RefusalsFilter{}); len(got) != 0 {
		t.Errorf("the log of refusals has %s", dump(got))
	}
}

// A person's No to a client is kept among the changes of the person
// (item 5).
func TestADeniedClientIsKept(t *testing.T) {
	ctx := context.Background()
	s := openUsers(t, filepath.Join(t.TempDir(), "acme.fado"), &still{now: time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)})
	oauthPeople(t, s)
	id, err := s.AskConsent(ctx, Asked{Client: claude, RedirectURI: claude.RedirectURIs[0], Challenge: challengeOf(verifier), State: "x", Resource: acmeServer + claude.Address})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Deny(ctx, id, annUser); err != nil {
		t.Fatal(err)
	}
	changes, err := s.UserChanges(ctx, "ann", annUser)
	if err != nil {
		t.Fatal(err)
	}
	last := changes[len(changes)-1]
	if last.What != ClientDenied || last.By != "ann" || last.Client == nil || *last.Client != (DeniedClient{ID: claude.ID, Name: claude.Name, Address: AddressAgents}) || last.User != nil {
		t.Errorf("the change is %s", dump(last))
	}
}
