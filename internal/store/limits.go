package store

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/FadoDB/fadodb/internal/formula"
	"github.com/FadoDB/fadodb/internal/model"
)

// What a use costs, and the limit it stops at (ADR-0138). The host
// program gives the rates; the engine works out what each reply cost and
// keeps it as one more number of the reply, adds up the month, and at the
// limit a person set sends nothing more over the connection until the
// limit is raised or the next month begins. Connections that are counted
// together share one limit (ADR-0141). It holds no price of its own
// and tells none: an error about the rates names their place and never a
// figure.

// UsageCost says what the replies on a connection cost, for the requests
// that went with the server's secrets (ADR-0138, item 1). Name is the
// name the cost is counted under, beside the counts. Per is how many of a
// number a rate is for; 0 is 1. Size are the counts that add up to the
// size of a request, which UsageRate.Over is compared with.
type UsageCost struct {
	Name  string
	Per   float64
	Size  []string
	Rates []UsageRate
}

// UsageRate is what each number of a reply costs. What is the name of
// what was used, letter for letter, or AnyUse for a name without a rate
// of its own. From is the first day it holds, as YYYY-MM-DD, "" for
// always; the rates of a name from a later day replace all its earlier
// ones. Over is the size a request has to be larger than, 0 for any. Each
// gives the rate of every count by its name.
type UsageRate struct {
	What string
	From string
	Over float64
	Each map[string]float64
}

// AnyUse is the name of the rates for what has none of its own.
const AnyUse = "*"

// costOf is a UsageCost as checked: the rates by name, those of the
// latest day first, and in them those of the largest size first. The
// rates of a step are in the order of the counts.
type costOf struct {
	name  string
	per   float64
	size  []int
	rates map[string][]ratesFrom
}

type ratesFrom struct {
	day   int64
	steps []rateStep
}

type rateStep struct {
	over float64
	each []float64
}

// always is the day of a rate that names none: before every other.
const always = math.MinInt64

// readCost checks what the host program says the replies on a connection
// cost: every day, size and name has a rate, and every rate has every
// count, so that nothing costs nothing because it was forgotten
// (ADR-0138, item 2).
func readCost(connection string, counts []usageCount, given *UsageCost) (*costOf, *Error) {
	bad := func(format string, args ...any) (*costOf, *Error) {
		return nil, errf(CodeBadValue, "", "the cost of "+connection+": "+format, args...)
	}
	at := func(name string) int {
		return slices.IndexFunc(counts, func(c usageCount) bool { return c.name == name })
	}
	if reason := model.NameReason(given.Name); reason != "" {
		return bad("its name is %q: %s", given.Name, reason)
	}
	if slices.ContainsFunc(counts, func(c usageCount) bool { return strings.EqualFold(c.name, given.Name) }) {
		return bad("it is named %s, as one of the counts is", given.Name)
	}
	c := &costOf{name: given.Name, per: given.Per, rates: map[string][]ratesFrom{}}
	if c.per == 0 {
		c.per = 1
	}
	if !(c.per > 0) || math.IsInf(c.per, 0) {
		return bad("per is how many a rate is for, a number above 0")
	}
	for _, name := range given.Size {
		i := at(name)
		if i < 0 || slices.Contains(c.size, i) {
			return bad("size has %q, which is no count, or is there twice", name)
		}
		c.size = append(c.size, i)
	}
	for i, r := range given.Rates {
		which := "rate " + strconv.Itoa(i+1)
		if r.What == "" || len([]rune(r.What)) > maxUsageName {
			return bad("%s has no what: the name of what was used, or %q for any other", which, AnyUse)
		}
		which += ", of " + strconv.Quote(r.What)
		day := int64(always)
		if r.From != "" {
			t, err := time.Parse(time.DateOnly, r.From)
			if err != nil {
				return bad(`%s: from is the first day it holds, written as "2027-03-01"`, which)
			}
			day = formula.Day(t.Year(), int(t.Month()), t.Day()).Days()
			which += " from " + r.From
		}
		switch {
		case !(r.Over >= 0) || math.IsInf(r.Over, 0):
			return bad("%s: over is a size, a number of 0 or more", which)
		case r.Over > 0 && len(c.size) == 0:
			return bad("%s has over, and size does not say which counts make the size of a request", which)
		}
		step := rateStep{over: r.Over, each: make([]float64, len(counts))}
		for name, rate := range r.Each {
			i := at(name)
			switch {
			case i < 0:
				return bad("%s has %q, which is none of the counts", which, name)
			case !(rate >= 0) || math.IsInf(rate, 0):
				return bad("%s: the rate of %s is not a number of 0 or more", which, name)
			}
			step.each[i] = rate
		}
		for _, count := range counts {
			if _, has := r.Each[count.name]; !has {
				return bad("%s leaves out %s: what is free has the rate 0", which, count.name)
			}
		}
		periods := c.rates[r.What]
		p := slices.IndexFunc(periods, func(p ratesFrom) bool { return p.day == day })
		if p < 0 {
			p, periods = len(periods), append(periods, ratesFrom{day: day})
		}
		if slices.ContainsFunc(periods[p].steps, func(had rateStep) bool { return had.over == step.over }) {
			return bad("%s is there twice for one size", which)
		}
		periods[p].steps = append(periods[p].steps, step)
		c.rates[r.What] = periods
	}
	if c.rates[AnyUse] == nil {
		return bad("no rate is for %q, any name that has none of its own", AnyUse)
	}
	names := make([]string, 0, len(c.rates))
	for name := range c.rates {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		periods := c.rates[name]
		sort.Slice(periods, func(i, j int) bool { return periods[i].day > periods[j].day })
		if periods[len(periods)-1].day != always {
			return bad("the rates of %q all have a from: one without it holds before the first of those days", name)
		}
		for _, p := range periods {
			sort.Slice(p.steps, func(i, j int) bool { return p.steps[i].over > p.steps[j].over })
			if p.steps[len(p.steps)-1].over == 0 {
				continue
			}
			from := ""
			if p.day != always {
				from = " from " + formula.Render(formula.Date(p.day))
			}
			return bad("the rates of %q%s all have an over: one without it holds for the smaller requests", name, from)
		}
	}
	return c, nil
}

// of is what a reply cost: what was used, on which day, and its numbers
// in the order of the counts, below 0 where the reply gave none.
func (c *costOf) of(what string, day int64, amounts []float64) float64 {
	periods := c.rates[what]
	if periods == nil {
		periods = c.rates[AnyUse]
	}
	size := 0.0
	for _, i := range c.size {
		size += max(amounts[i], 0)
	}
	for _, p := range periods {
		if day < p.day {
			continue
		}
		for _, step := range p.steps {
			if step.over > 0 && size <= step.over {
				continue
			}
			sum := 0.0
			for i, rate := range step.each {
				sum += max(amounts[i], 0) * rate
			}
			return sum / c.per
		}
	}
	return 0
}

// monthUsed is what was used since the month began, by connection, whose
// secrets and the name of the number. It is read from the rows the first
// time it is asked for, and again when the month has changed; between, a
// reply that is counted is added to it.
type monthUsed struct {
	mu sync.Mutex
	// first is the first day of the month and next that of the one after,
	// both 0 before anything was read.
	first, next int64
	// seq is the last reply the sums were read with: one that is told
	// here and was in them already is not added twice.
	seq  int64
	sums map[usedKey]float64
}

type usedKey struct{ connection, secrets, name string }

// usedNumber is one number of a reply as it is kept.
type usedNumber struct {
	name   string
	amount float64
}

// add adds a reply that was counted.
func (m *monthUsed) add(day, seq int64, connection, secrets string, numbers []usedNumber) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if day < m.first || day >= m.next || seq <= m.seq {
		return
	}
	for _, n := range numbers {
		m.sums[usedKey{strings.ToLower(connection), secrets, n.name}] += n.amount
	}
}

// monthOf is the month a moment is in, in the database's time zone: its
// first day, that of the next month, and the moment the next begins.
func (s *Store) monthOf(now time.Time) (first, next int64, begins time.Time) {
	y, m, _ := now.In(s.zone).Date()
	ny, nm, _ := time.Date(y, m+1, 1, 0, 0, 0, 0, time.UTC).Date()
	first, next = formula.Day(y, int(m), 1).Days(), formula.Day(ny, int(nm), 1).Days()
	begins = time.Date(ny, nm, 1, 0, 0, 0, 0, s.zone)
	if s.dayIn(begins) < next {
		// The clocks go forward at that midnight: it is an hour later.
		begins = begins.Add(time.Hour)
	}
	return first, next, begins
}

// together are the connections one limit holds for, in small letters: a
// connection, with those that are counted with it, and the one whose
// limit it is before the others (ADR-0141, item 5).
func (s *Store) together(connection string) []string {
	key := strings.ToLower(connection)
	if u := s.uses[key]; u != nil {
		return u.head().keys
	}
	return []string{key}
}

// usedInMonth adds up the numbers of the names over a connection, and
// over those counted with it, in the month of now. With read it reads the
// rows when it has not yet; without, it says false for a month it does
// not know, and asks the store nothing.
func (s *Store) usedInMonth(ctx context.Context, now time.Time, connection, secrets string, names []string, read bool) (float64, bool, error) {
	day, m := s.dayIn(now), &s.month
	m.mu.Lock()
	defer m.mu.Unlock()
	if day < m.first || day >= m.next {
		if !read {
			return 0, false, nil
		}
		first, next, _ := s.monthOf(now)
		if err := s.readMonth(ctx, m, first, next); err != nil {
			return 0, false, err
		}
	}
	sum := 0.0
	for _, key := range s.together(connection) {
		for _, name := range names {
			sum += m.sums[usedKey{key, secrets, name}]
		}
	}
	return sum, true, nil
}

// readMonth reads what a month used, in one statement, so that the last
// reply it names is the last one in the sums. The caller holds the lock.
func (s *Store) readMonth(ctx context.Context, m *monthUsed, first, next int64) error {
	rows, err := s.db.QueryContext(ctx, "SELECT CAST('' AS TEXT), CAST('' AS TEXT), CAST('' AS TEXT), CAST(COALESCE(MAX(seq), 0) AS REAL) FROM fado_usage"+
		" UNION ALL SELECT u.connection, u.secrets, c.name, SUM(c.amount) FROM fado_usage u JOIN fado_usage_counts c ON c.reply = u.seq WHERE u.day >= ? AND u.day < ? GROUP BY u.connection, u.secrets, c.name", first, next)
	if err != nil {
		return storageErr("read what the month used", err)
	}
	defer rows.Close()
	sums, seq := map[usedKey]float64{}, int64(0)
	for rows.Next() {
		var k usedKey
		var amount float64
		if err := rows.Scan(&k.connection, &k.secrets, &k.name, &amount); err != nil {
			return storageErr("read what the month used", err)
		}
		if k.connection == "" {
			seq = int64(amount)
			continue
		}
		k.connection = strings.ToLower(k.connection)
		sums[k] += amount
	}
	if err := rows.Err(); err != nil {
		return storageErr("read what the month used", err)
	}
	m.first, m.next, m.seq, m.sums = first, next, seq, sums
	return nil
}

// monthLimit is how much a month may use over a connection with one set
// of secrets, and the names of the numbers it is added up from, as they
// were when it was set. A person set it, or the host program gave it,
// and then by is empty. It is never changed in place.
type monthLimit struct {
	connection string
	amount     float64
	of         []string
	by         Defined
}

func limitKey(connection, secrets string) string {
	return strings.ToLower(connection) + "/" + secrets
}

// andList is names as a sentence lists them: a, b and c.
func andList(names []string) string {
	last := len(names) - 1
	return strings.Join(names[:last], ", ") + " and " + names[last]
}

// limitDetail is the change of a limit as fado_connection_changes keeps
// it: a limit of nil says that it was taken away. For names the
// connections that were counted together then, all of which it was set or
// taken away for; it is absent for one alone (ADR-0141, items 6 and 11).
type limitDetail struct {
	Secrets string   `json:"secrets"`
	Limit   *float64 `json:"limit"`
	Of      []string `json:"of,omitempty"`
	For     []string `json:"for,omitempty"`
}

// put makes a change of a limit in the limits people set: what it says is
// kept with l's connection, in place of what each connection it is for
// had. l is the limit it sets, when it sets one.
func (d *limitDetail) put(limits map[string]*monthLimit, l *monthLimit) {
	for _, name := range d.For {
		delete(limits, limitKey(name, d.Secrets))
	}
	key := limitKey(l.connection, d.Secrets)
	if d.Limit == nil {
		delete(limits, key)
		return
	}
	l.amount, l.of = *d.Limit, d.Of
	limits[key] = l
}

// loadLimits reads the limits people set into memory, as loadChoices does
// the choices, and has every action that waits at a limit looked at
// again: the host program may count otherwise now, or give another limit.
func (s *Store) loadLimits(ctx context.Context) error {
	rows, err := s.writer.QueryContext(ctx, "SELECT connection, at, by_id, by_kind, by_for, detail FROM fado_connection_changes WHERE what = ? ORDER BY seq", ConnectionLimitSet)
	if err != nil {
		return storageErr("read the limits of the connections", err)
	}
	defer rows.Close()
	limits := map[string]*monthLimit{}
	for rows.Next() {
		var detail string
		l := &monthLimit{}
		if err := rows.Scan(&l.connection, &l.by.At, &l.by.By, &l.by.Kind, &l.by.For, &detail); err != nil {
			return storageErr("read the limits of the connections", err)
		}
		var said limitDetail
		if err := json.Unmarshal([]byte(detail), &said); err != nil || said.Secrets != SecretsOwn && said.Secrets != SecretsServer {
			// Not taken for none: somebody set it to be stopped at.
			return &Error{Code: CodeStorage, Message: "the limit of the connection " + l.connection + " does not read"}
		}
		said.put(limits, l)
	}
	if err := rows.Err(); err != nil {
		return storageErr("read the limits of the connections", err)
	}
	s.monthLimits.Store(&limits)
	return s.lookAgain(ctx, s.writer, "")
}

// limitOf is the limit that holds over a connection with one set of
// secrets: the one a person set, else for the server's secrets the one
// the host program gives (ADR-0138, item 8); nil for none.
//
// Connections that are counted together have one, which people set for all
// of them. Until they do, each may have one from before, and the lowest
// holds for all; one that was set in what is counted no more stops them,
// and is the lowest (ADR-0141, item 11).
func (s *Store) limitOf(connection, secrets string) *monthLimit {
	var limits map[string]*monthLimit
	if set := s.monthLimits.Load(); set != nil {
		limits = *set
	}
	u := s.uses[strings.ToLower(connection)]
	if u == nil {
		return limits[limitKey(connection, secrets)]
	}
	u = u.head()
	holds := limits[limitKey(u.keys[0], secrets)]
	if holds == nil && secrets == SecretsServer {
		holds = u.first
	}
	for _, key := range u.keys[1:] {
		if l := limits[limitKey(key, secrets)]; l != nil && (holds == nil || l.below(holds, u.measure(secrets))) {
			holds = l
		}
	}
	// Whatever is set, and where nothing is, the server's secrets go no
	// further than the operator lets them (ADR-0147, item 4).
	if secrets == SecretsServer && u.most != nil && (holds == nil || u.most.below(holds, u.measure(secrets))) {
		holds = u.most
	}
	return holds
}

// below says whether a limit lets less through than another, where the
// use is measured in these numbers: one that was set in others lets
// nothing through.
func (l *monthLimit) below(other *monthLimit, measure []string) bool {
	if !slices.Equal(other.of, measure) {
		return false
	}
	return l.amount < other.amount || !slices.Equal(l.of, measure)
}

// atLimit says why nothing goes over a connection with these secrets now:
// limit_reached when the month has used what its limit gives, and nil
// when a request may go. read is usedInMonth's.
//
// A limit set in numbers that are no longer the ones it would be measured
// in now stops the requests too (ADR-0138, item 11): the figure says
// nothing in another measure.
func (s *Store) atLimit(ctx context.Context, now time.Time, connection, secrets string, read bool) *Error {
	l := s.limitOf(connection, secrets)
	if l == nil {
		return nil
	}
	u := s.uses[strings.ToLower(connection)]
	if u == nil || !slices.Equal(l.of, u.measure(secrets)) {
		over := "it"
		if u != nil && len(u.head().names) > 1 {
			over = "the connections " + andList(u.head().names)
		}
		return hintf(CodeLimitReached, "", "the limit of the connection "+l.connection+" for a month was set in what is counted no more, so nothing is sent over "+over+" until a person sets it again",
			"a database administrator sets the limit, or takes it away, with set_connection")
	}
	used, known, err := s.usedInMonth(ctx, now, connection, secrets, l.of, read)
	if err != nil {
		return asError(err)
	}
	if !known || used < l.amount {
		return nil
	}
	if names := u.head().names; len(names) > 1 {
		return hintf(CodeLimitReached, "", "the connections "+andList(names)+" have reached the limit they share for this month: nothing is sent over them until a person raises the limit or the next month begins",
			"a database administrator raises it with set_connection, over any of them")
	}
	return hintf(CodeLimitReached, "", "the connection "+l.connection+" has reached its limit for this month: nothing is sent over it until a person raises the limit or the next month begins",
		"a database administrator raises it with set_connection")
}

// rest leaves an action waiting at the limit of its connection (ADR-0138,
// item 9), in the transaction the caller began: pending as it was, with
// none of its attempts used, until the next month begins. When the limit
// was raised or the action defined again between the look at the limit
// and this mark, which holds the writer as those do, it is due at once.
func (s *Store) rest(ctx context.Context, row *outboxRow, failure *Error, now time.Time) error {
	due := now
	if a := s.actionNamed(row.action); a != nil && a.spec.Connection != "" {
		if used, _ := s.chosenSecrets(a.spec.Connection); s.atLimit(ctx, now, a.spec.Connection, used, false) != nil {
			_, _, due = s.monthOf(now)
		}
	}
	if _, err := s.writer.ExecContext(ctx, `UPDATE outbox SET due_at = ?, error_code = ?, error_message = ? WHERE event_id = ? AND idx = ?`,
		due.Unix(), failure.Code, failure.Message, row.eventID, row.idx); err != nil {
		return storageErr("leave the action waiting", err)
	}
	s.resting.Store(true)
	return nil
}

// lookAgain makes the actions that wait at a limit due, those of one
// action or with "" all of them: what still is at its limit rests again.
func (s *Store) lookAgain(ctx context.Context, w execer, action string) error {
	text, args := `UPDATE outbox SET due_at = ? WHERE status = ? AND error_code = ?`, []any{s.now().Unix(), ActionPending, CodeLimitReached}
	if action != "" {
		text, args = text+" AND UPPER(action) = ?", append(args, strings.ToUpper(action))
	}
	if _, err := w.ExecContext(ctx, text, args...); err != nil {
		return storageErr("have the waiting actions looked at again", err)
	}
	return nil
}

// restingOver counts the actions that wait at the limit of a connection.
func (s *Store) restingOver(ctx context.Context, connection string) (int64, error) {
	if !s.resting.Load() {
		return 0, nil
	}
	rows, err := s.db.QueryContext(ctx, "SELECT action, COUNT(*) FROM outbox WHERE status = ? AND error_code = ? AND due_at > ? GROUP BY action", ActionPending, CodeLimitReached, s.now().Unix())
	if err != nil {
		return 0, storageErr("count the actions that wait", err)
	}
	defer rows.Close()
	all := int64(0)
	for rows.Next() {
		var action string
		var n int64
		if err := rows.Scan(&action, &n); err != nil {
			return 0, storageErr("count the actions that wait", err)
		}
		if a := s.actionNamed(action); a != nil && strings.EqualFold(a.spec.Connection, connection) {
			all += n
		}
	}
	return all, storageErr("count the actions that wait", rows.Err())
}

// nearLimit is how much of a limit is used when an administrator is told
// that it is near (ADR-0147, item 6).
const nearLimit = 0.8

// LimitNews says that a month has used most of what a limit gives, or all
// of it (ADR-0147, item 6). Connections are the ones the limit holds for,
// the one it is kept with first, and Secrets whose secrets they go with.
// Used is the part of the limit that is used, 1 or more when it is
// reached.
type LimitNews struct {
	Connections []string
	Secrets     string
	Used        float64
	Reached     bool
}

// tellLimit tells that the month has come near the limit of a connection,
// or to it, once for each and for each limit: a limit that is raised is
// told of again. It is called after a reply was counted. That it was told
// is kept among the connection's changes, by nobody, before anybody is
// told, so that a server which starts again does not say it twice.
func (s *Store) tellLimit(ctx context.Context, now time.Time, u *usageOf, secrets string) {
	l := s.limitOf(u.connection, secrets)
	if l == nil || !slices.Equal(l.of, u.measure(secrets)) || l.amount == 0 {
		return
	}
	used, known, err := s.usedInMonth(ctx, now, u.connection, secrets, l.of, false)
	if err != nil || !known || used < nearLimit*l.amount {
		return
	}
	head := u.head()
	what := ConnectionLimitNear
	if used >= l.amount {
		what = ConnectionLimitReached
	}
	first, _, _ := s.monthOf(now)
	detail, _ := json.Marshal(limitTold{Secrets: secrets, Limit: l.amount, Of: l.of, Month: formula.Render(formula.Date(first))})
	key := what + "\x00" + head.keys[0] + "\x00" + string(detail)
	if _, told := s.told.LoadOrStore(key, true); told {
		return
	}
	fresh := false
	if err := s.writeUsers(ctx, func(w execer, at int64) error {
		var seen int
		if err := s.writer.QueryRowContext(ctx, "SELECT COUNT(*) FROM fado_connection_changes WHERE connection = ? AND what = ? AND detail = ?", head.connection, what, string(detail)).Scan(&seen); err != nil {
			return storageErr("read whether a limit was told of", err)
		}
		if seen > 0 {
			return nil
		}
		fresh = true
		_, err := w.ExecContext(ctx, "INSERT INTO fado_connection_changes (connection, what, at, by_id, by_kind, by_for, detail) VALUES (?, ?, ?, '', '', '', ?)", head.connection, what, at, string(detail))
		return storageErr("record that a limit is near", err)
	}, func() {}); err != nil {
		// Nobody was told, so the next reply tries again.
		s.told.Delete(key)
		return
	}
	if fresh && s.limitNewsFn != nil {
		s.limitNewsFn(LimitNews{Connections: head.names, Secrets: secrets, Used: used / l.amount, Reached: used >= l.amount})
	}
}

// limitTold is what the change says of a limit that was told of.
type limitTold struct {
	Secrets string   `json:"secrets"`
	Limit   float64  `json:"limit"`
	Of      []string `json:"of"`
	Month   string   `json:"month"`
}
