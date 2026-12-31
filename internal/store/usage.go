package store

import (
	"context"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/FadoDB/fadodb/internal/formula"
	"github.com/FadoDB/fadodb/internal/model"
)

// What the requests over a connection used (ADR-0134, items 6 to 8). The
// host program says, by connection, where a reply names what was used and
// where its numbers are; the store keeps a row for every reply, whichever
// action sent the request, and usage adds them up. It is said for the
// connection and not in an action, so that an action somebody writes
// tomorrow is counted too.

// UsageOf says what to count in the replies to the requests over a
// connection: What is the path to the name of what was used, such as the
// model, "" when there is none, and Counts gives the path to each number
// by the name it is kept under. A path goes into the body of the reply as
// JSONVALUE's does.
//
// Cost says what a reply costs that came for the server's secrets, nil
// for nothing. Total names the counts that a limit in counts adds up, all
// of them when it is empty. Limit is how much a month may use with the
// server's secrets until a person sets another limit, in the cost, or in
// the counts of Total without one; nil for no limit (ADR-0138). Most is
// the highest limit anybody may set for them, and holds as the limit
// where none is set; nil for none. Included is how much of a month the
// operator gives, which administrators are told and which stops nothing;
// nil for nothing said. Both are measured as Limit is (ADR-0147).
//
// With names another connection of these, and stands alone: the replies
// are counted as those of that one, at its rates, and one limit holds for
// both and for every other that is counted with it (ADR-0141).
type UsageOf struct {
	With   string
	What   string
	Counts map[string]string
	Total  []string
	Cost   *UsageCost
	Limit  *float64

	Most, Included *float64
}

// usageOf is a UsageOf as checked, its counts by name.
type usageOf struct {
	connection string
	what       string
	counts     []usageCount
	// total are the names a limit in counts adds up, and costed the one
	// name a limit in the cost does; cost is nil and costed empty when
	// nothing says what a reply costs. first is the limit the host
	// program gives, nil for none.
	total  []string
	costed []string
	cost   *costOf
	first  *monthLimit
	// most is the highest limit anybody may set for the server's secrets,
	// nil for none, and included how much of a month the operator gives,
	// nil for nothing said (ADR-0147, items 4 and 5).
	most     *monthLimit
	included *float64
	// with is the use this one is counted with, nil when it stands on its
	// own; then names are the connections counted together and keys their
	// names in small letters, its own first in both.
	with  *usageOf
	names []string
	keys  []string
}

// head is the use whose limits hold for this one: the one it is counted
// with, or itself (ADR-0141, item 5).
func (u *usageOf) head() *usageOf {
	if u.with != nil {
		return u.with
	}
	return u
}

// measure is what a limit is kept in for requests that go with these
// secrets: the cost for the server's when there is one, else the counts
// (ADR-0138, item 6). The rates are the operator's, and say nothing of
// what the organisation's own secrets cost.
func (u *usageOf) measure(secrets string) []string {
	if secrets == SecretsServer && u.cost != nil {
		return u.costed
	}
	return u.total
}

type usageCount struct{ name, path string }

// The most numbers counted on a connection, the longest name of what was
// used that is kept, in characters, and the most rows usage answers.
const (
	maxUsageCounts = 20
	maxUsageName   = 200
	maxUsageRows   = 10_000
)

// usageDDL makes the table of the replies counted, a row each, and the
// table of their numbers, each with the seq of its reply. day is the day in the database's time zone, in
// days since the epoch; document is "Class/id".
var usageDDL = []string{
	`CREATE TABLE IF NOT EXISTS fado_usage (seq INTEGER PRIMARY KEY, at INTEGER NOT NULL, day INTEGER NOT NULL, connection TEXT NOT NULL, secrets TEXT NOT NULL, what TEXT NOT NULL, action TEXT NOT NULL, app TEXT NOT NULL, class TEXT NOT NULL, document TEXT NOT NULL, by_id TEXT NOT NULL, by_kind TEXT NOT NULL, by_for TEXT NOT NULL)`,
	`CREATE INDEX IF NOT EXISTS fado_usage_day ON fado_usage (day)`,
	`CREATE TABLE IF NOT EXISTS fado_usage_counts (reply INTEGER NOT NULL, name TEXT NOT NULL, amount REAL NOT NULL, PRIMARY KEY (reply, name))`,
}

// cutTo is a text with at most n characters of it.
func cutTo(text string, n int) string {
	for i := range text {
		if n == 0 {
			return text[:i]
		}
		n--
	}
	return text
}

// CheckUsage says what is wrong with what a host program says to count,
// before a database is opened with it as Options.Usage; nil for nothing.
func CheckUsage(given map[string]UsageOf) error {
	if _, e := readUsage(given); e != nil {
		return e
	}
	return nil
}

// readUsage checks what the host program says to count.
func readUsage(given map[string]UsageOf) (map[string]*usageOf, *Error) {
	if len(given) == 0 {
		return nil, nil
	}
	out, with := make(map[string]*usageOf, len(given)), map[string]string{}
	for connection, u := range given {
		if reason := model.NameReason(connection); reason != "" {
			return nil, errf(CodeBadValue, "", "Usage has %q, which no definition can name: %s", connection, reason)
		}
		key := strings.ToLower(connection)
		if out[key] != nil {
			return nil, errf(CodeBadValue, "", "Usage has %s twice; names differ in case only", connection)
		}
		if u.With != "" {
			if u.What != "" || len(u.Counts) > 0 || len(u.Total) > 0 || u.Cost != nil || u.Limit != nil || u.Most != nil || u.Included != nil {
				return nil, errf(CodeBadValue, "", "the usage of %s is with %s and says more: what is counted, what it costs and the limit are said once, for %s", connection, u.With, u.With)
			}
			out[key], with[key] = &usageOf{connection: connection}, u.With
			continue
		}
		if u.What != "" && !isPath(u.What) {
			return nil, errf(CodeBadValue, "", "what of the usage of %s is %q, which is no path: names and numbers joined by dots, such as usage.input_tokens", connection, u.What)
		}
		if len(u.Counts) == 0 || len(u.Counts) > maxUsageCounts {
			return nil, errf(CodeBadValue, "", "the usage of %s counts %d numbers; it counts from 1 to %d", connection, len(u.Counts), maxUsageCounts)
		}
		kept, seen := &usageOf{connection: connection, what: u.What}, map[string]bool{}
		for name, path := range u.Counts {
			if reason := model.NameReason(name); reason != "" {
				return nil, errf(CodeBadValue, "", "the usage of %s counts %q: %s", connection, name, reason)
			}
			if seen[strings.ToLower(name)] {
				return nil, errf(CodeBadValue, "", "the usage of %s counts %s twice; names differ in case only", connection, name)
			}
			seen[strings.ToLower(name)] = true
			if !isPath(path) {
				return nil, errf(CodeBadValue, "", "%s of the usage of %s is at %q, which is no path: names and numbers joined by dots, such as usage.input_tokens", name, connection, path)
			}
			kept.counts = append(kept.counts, usageCount{name, path})
		}
		sort.Slice(kept.counts, func(i, j int) bool { return kept.counts[i].name < kept.counts[j].name })
		for _, c := range kept.counts {
			if len(u.Total) == 0 || slices.Contains(u.Total, c.name) {
				kept.total = append(kept.total, c.name)
			}
		}
		if len(u.Total) > 0 && len(kept.total) != len(u.Total) {
			return nil, errf(CodeBadValue, "", "the total of %s adds up each of the counts at most once, and it has one that is none of them or is there twice", connection)
		}
		if u.Cost != nil {
			cost, e := readCost(connection, kept.counts, u.Cost)
			if e != nil {
				return nil, e
			}
			kept.cost, kept.costed = cost, []string{cost.name}
		}
		if u.Limit != nil {
			if !(*u.Limit >= 0) || math.IsInf(*u.Limit, 0) {
				return nil, errf(CodeBadValue, "", "the limit of %s is not a number of 0 or more", connection)
			}
			kept.first = &monthLimit{connection: connection, amount: *u.Limit, of: kept.measure(SecretsServer)}
		}
		if u.Most != nil {
			if !(*u.Most >= 0) || math.IsInf(*u.Most, 0) {
				return nil, errf(CodeBadValue, "", "the most of %s is not a number of 0 or more", connection)
			}
			if u.Limit != nil && *u.Limit > *u.Most {
				return nil, errf(CodeBadValue, "", "the limit of %s is above its most, the highest limit anybody may set", connection)
			}
			kept.most = &monthLimit{connection: connection, amount: *u.Most, of: kept.measure(SecretsServer)}
		}
		if u.Included != nil {
			if !(*u.Included >= 0) || math.IsInf(*u.Included, 0) {
				return nil, errf(CodeBadValue, "", "what is included of %s is not a number of 0 or more", connection)
			}
			included := *u.Included
			kept.included = &included
		}
		kept.names, kept.keys = []string{connection}, []string{key}
		out[key] = kept
	}
	for _, key := range slices.Sorted(maps.Keys(with)) {
		connection, other := out[key].connection, strings.ToLower(with[key])
		head, further := out[other], with[other]
		switch {
		case head == nil:
			return nil, errf(CodeBadValue, "", "with of the usage of %s is %q, whose replies are not counted", connection, with[key])
		case other == key:
			return nil, errf(CodeBadValue, "", "with of the usage of %s is %s itself: it names another connection", connection, connection)
		case further != "":
			return nil, errf(CodeBadValue, "", "with of the usage of %s is %s, which is counted with another itself: name one that says what to count", connection, head.connection)
		}
		head.names, head.keys = append(head.names, connection), append(head.keys, key)
		*out[key] = usageOf{connection: connection, what: head.what, counts: head.counts, total: head.total, costed: head.costed, cost: head.cost, with: head}
	}
	return out, nil
}

// isPath says whether a text is a path into a json value.
func isPath(path string) bool {
	for _, seg := range strings.Split(path, ".") {
		if strings.TrimSpace(seg) == "" {
			return false
		}
	}
	return true
}

// countUse keeps a reply of 2xx to a request over a connection that is
// counted (ADR-0134, item 7). It is called as soon as the reply is there, before anything is made of it: the use
// is had, whatever becomes of the action. A row that cannot be written is
// lost and the action goes on, since asking again would use as much
// again.
func (x *sending) countUse(ctx context.Context, body formula.Value) {
	s := x.s
	u := s.uses[strings.ToLower(x.spec.Connection)]
	if u == nil {
		return
	}
	what, amounts := "", make([]float64, len(u.counts))
	for i := range amounts {
		amounts[i] = -1
	}
	if !body.IsBlank() {
		if u.what != "" {
			at, _, _ := x.e.vm.JSONAt(body.Str(), u.what)
			name, _ := at.(string)
			what = cutTo(name, maxUsageName)
		}
		for i, c := range u.counts {
			at, _, err := x.e.vm.JSONAt(body.Str(), c.path)
			if n, is := at.(float64); err == nil && is && n >= 0 && !math.IsInf(n, 0) {
				amounts[i] = n
			}
		}
	}
	now := s.now()
	day := s.dayIn(now)
	numbers := make([]usedNumber, 0, len(u.counts)+1)
	for i, c := range u.counts {
		if amounts[i] >= 0 {
			numbers = append(numbers, usedNumber{c.name, amounts[i]})
		}
	}
	// What it cost is one more number, worked out once, with the rates of
	// this day (ADR-0138, item 3).
	if u.cost != nil && x.whose == SecretsServer && len(numbers) > 0 {
		if cost := u.cost.of(what, day, amounts); !math.IsInf(cost, 0) {
			numbers = append(numbers, usedNumber{u.cost.name, cost})
		}
	}
	var class, app, document string
	if ev := x.call.Event; ev != nil {
		class, document = ev.Class, ev.Class+"/"+ev.DocID
		if cls, e := s.class(ev.Class); e == nil {
			app = cls.cls.App
		}
	}
	// The app the rule says the work is for comes before the one of the
	// class, where the database has it (ADR-0147, item 1).
	if named := s.appNamed(x.call.app); named != "" {
		app = named
	}
	by := x.call.by
	// The caller may have given up, as a server that stops does; what was
	// used was used all the same.
	ctx = context.WithoutCancel(ctx)
	var seq int64
	if s.saveLog(ctx, 1, func(ctx context.Context, w *logTo) error {
		if _, err := w.ExecContext(ctx, "INSERT INTO fado_usage (at, day, connection, secrets, what, action, app, class, document, by_id, by_kind, by_for) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			now.Unix(), day, u.connection, x.whose, what, x.spec.Name, app, class, document, by.ID, by.Kind, by.For); err != nil {
			return storageErr("keep what a request used", err)
		}
		// The reply is the last row: one save of the log's writer runs at a
		// time.
		if err := w.conn.QueryRowContext(ctx, "SELECT MAX(seq) FROM fado_usage").Scan(&seq); err != nil {
			return storageErr("keep what a request used", err)
		}
		for _, n := range numbers {
			if _, err := w.ExecContext(ctx, "INSERT INTO fado_usage_counts (reply, name, amount) VALUES (?, ?, ?)", seq, n.name, n.amount); err != nil {
				return storageErr("keep what a request used", err)
			}
		}
		return nil
	}) == nil {
		// Before the action goes on, so that the next request over the
		// connection finds this one in the month (ADR-0138). Of the replies
		// one save took along, each adds its own, in any order: a month that
		// was read meanwhile says by its last reply which it holds.
		s.month.add(day, seq, u.connection, x.whose, numbers)
		s.tellLimit(ctx, now, u, x.whose)
	}
}

// dayIn is the day of a moment in the database's time zone, in days
// since the epoch.
func (s *Store) dayIn(t time.Time) int64 {
	y, m, d := t.In(s.zone).Date()
	return formula.Day(y, int(m), d).Days()
}

// UsageAsk is a question about what was used: Since, the first day, and
// Until, the day the period ends before, each as YYYY-MM-DD in the
// database's time zone and "" for no bound; and By, what the rows are
// added up by, each a name of UsageBy.
type UsageAsk struct {
	Since, Until string
	By           []string
}

// UsageBy are the names a question about what was used may add up by.
var UsageBy = []string{"day", "what", "user", "app", "class", "document", "action", "connection", "secrets"}

// usageColumns are the names of UsageBy as the table has them. The user
// is the person: the one the caller acted for, when it acted for
// somebody.
var usageColumns = map[string]string{
	"day": "u.day", "what": "u.what", "user": "CASE WHEN u.by_for <> '' THEN u.by_for ELSE u.by_id END", "app": "u.app", "class": "u.class",
	"document": "u.document", "action": "u.action", "connection": "u.connection", "secrets": "u.secrets",
}

// UsageRow is what was used by one combination of what the question adds
// up by: By gives the value of each, "" where there is none, such as the
// app of a class that belongs to none; Calls is how many replies there
// were, and Counts the sum of each number they gave.
type UsageRow struct {
	By     map[string]string  `json:"by,omitempty"`
	Calls  int64              `json:"calls"`
	Counts map[string]float64 `json:"counts"`
}

// Usage adds up what the requests over the counted connections used, for
// a database administrator (ADR-0134, item 8). The rows are in the order
// of what they are added up by. A question that adds up by nothing has
// one row.
func (s *Store) Usage(ctx context.Context, ask UsageAsk, opts ...Option) ([]UsageRow, error) {
	if _, e := s.keeper(ctx, opts, "read what the requests used"); e != nil {
		return nil, e
	}
	where, args := "", []any{}
	var bounds [2]int64
	for i, b := range []struct{ name, day, is string }{{"since", ask.Since, ">="}, {"until", ask.Until, "<"}} {
		if b.day == "" {
			continue
		}
		t, err := time.Parse(time.DateOnly, b.day)
		if err != nil {
			return nil, &Error{Code: CodeBadValue, Path: "/" + b.name, Message: b.name + " is a day, got " + strconv.Quote(b.day), Hint: `write a day as "2026-12-01"; the period ends before the day of until`}
		}
		bounds[i] = formula.Day(t.Year(), int(t.Month()), t.Day()).Days()
		where, args = where+" AND u.day "+b.is+" ?", append(args, bounds[i])
	}
	if ask.Since != "" && ask.Until != "" && bounds[1] <= bounds[0] {
		return nil, hintf(CodeBadValue, "", "the period ends before it begins", "give an until that is after since: a month is from its first day until the first day of the next")
	}
	columns, seen := "", map[string]bool{}
	for i, name := range ask.By {
		column, known := usageColumns[name]
		switch path := "/by/" + strconv.Itoa(i); {
		case !known:
			return nil, &Error{Code: CodeNotInValues, Path: path, Message: "what was used is not added up by " + strconv.Quote(name), Hint: "one of " + strings.Join(UsageBy, ", ")}
		case seen[name]:
			return nil, &Error{Code: CodeDuplicate, Path: path, Message: name + " is given twice"}
		}
		seen[name] = true
		columns += ", " + column
	}
	group := strings.TrimPrefix(columns, ", ")
	calls, sums := "", " GROUP BY c.name"+columns
	if group != "" {
		calls = " GROUP BY " + group
	}
	// One statement, so that the calls and the sums are of the same
	// replies: the calls of each combination, then the sums of each.
	rows, err := s.db.QueryContext(ctx, "SELECT CAST('' AS TEXT), COUNT(*)"+columns+" FROM fado_usage u WHERE 1 = 1"+where+calls+
		" UNION ALL SELECT c.name, SUM(c.amount)"+columns+" FROM fado_usage u JOIN fado_usage_counts c ON c.reply = u.seq WHERE 1 = 1"+where+sums, append(args, args...)...)
	if err != nil {
		return nil, storageErr("read what the requests used", err)
	}
	defer rows.Close()
	type added struct {
		key []string
		row UsageRow
	}
	list, byKey := []*added{}, map[string]*added{}
	values, day := make([]string, len(ask.By)), int64(0)
	var name string
	var amount float64
	into := []any{&name, &amount}
	for i := range ask.By {
		if ask.By[i] == "day" {
			into = append(into, &day)
			continue
		}
		into = append(into, &values[i])
	}
	for rows.Next() {
		if err := rows.Scan(into...); err != nil {
			return nil, storageErr("read what the requests used", err)
		}
		for i := range ask.By {
			if ask.By[i] == "day" {
				values[i] = formula.Render(formula.Date(day))
			}
		}
		key := strings.Join(values, "\x00")
		a := byKey[key]
		if a == nil {
			if len(list) == maxUsageRows {
				return nil, hintf(CodeOutOfRange, "", "the answer has more than "+strconv.Itoa(maxUsageRows)+" rows", "ask for a shorter period, or add up by less")
			}
			a = &added{key: append([]string(nil), values...), row: UsageRow{Counts: map[string]float64{}}}
			for i, by := range ask.By {
				if a.row.By == nil {
					a.row.By = make(map[string]string, len(ask.By))
				}
				a.row.By[by] = values[i]
			}
			byKey[key] = a
			list = append(list, a)
		}
		if name == "" {
			a.row.Calls = int64(amount)
			continue
		}
		a.row.Counts[name] = amount
	}
	if err := rows.Err(); err != nil {
		return nil, storageErr("read what the requests used", err)
	}
	sort.Slice(list, func(i, j int) bool {
		for k := range list[i].key {
			if list[i].key[k] != list[j].key[k] {
				return list[i].key[k] < list[j].key[k]
			}
		}
		return false
	})
	out := make([]UsageRow, len(list))
	for i, a := range list {
		out[i] = a.row
	}
	return out, nil
}
