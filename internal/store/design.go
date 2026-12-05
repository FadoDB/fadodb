package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/FadoDB/fadodb/internal/formula"
	"github.com/FadoDB/fadodb/internal/model"
)

// An app keeps its design as documents of a class the engine brings,
// DesignRecord (ADR-0114): its plan, its decisions with their reasons,
// and notes, each about the app, a class, a table or one of their parts,
// by links in its list about. Everything documents have holds for them:
// history, events, comments, query and the stream. What the engine does
// besides:
//
//   - it defines the class when it opens a database, as it defines
//     Substitution, unless the database holds a class or a table of the
//     name of its own (item 16), and then it has no records;
//   - it refuses a link that is none of the ten forms (item 7);
//   - confirm and revise empty changes (item 12);
//   - in the commit that defines a new version of a class or a table, it
//     sends each confirmed record about a part of it that changed to
//     review, as itself, and writes what changed (item 11);
//   - get_app, get_class and get_table say how many records are about
//     the thing in each state (item 10);
//   - a package carries the app's records, and an import brings them
//     (items 13 to 15): apppackage.go and appdata.go.

// designKey is the key of the class in the store's maps.
var designKey = strings.ToUpper(model.DesignRecordClass)

// designRecords answers the class of the records when the database holds
// the engine's own, nil otherwise. The caller holds mu or cmu.
func (s *Store) designRecords() *class {
	if c := s.classes[designKey]; c != nil && c.design {
		return c
	}
	return nil
}

// ownsDesign reports whether the database takes the engine's class of
// design records: one that holds no class or table of the name, or the
// class the engine defined before. A class or a table a designer made
// under the name before this engine is kept, and the database has no
// records (ADR-0114, item 16).
func (s *Store) ownsDesign(ctx context.Context) (bool, error) {
	if _, taken := s.tables[designKey]; taken {
		return false, nil
	}
	if _, held := s.classes[designKey]; !held {
		return true, nil
	}
	var by sql.NullString
	err := s.writer.QueryRowContext(ctx, "SELECT defined_by FROM definitions WHERE what = ? AND name = ? AND version = 1", DefinitionClass, model.DesignRecordClass).Scan(&by)
	switch {
	case err == sql.ErrNoRows:
		return false, nil
	case err != nil:
		return false, storageErr("read who defined "+model.DesignRecordClass, err)
	}
	return by.String == engineActor.ID, nil
}

// designVar is the variable of the class of that name.
func (c *class) designVar(name string) *cvar { return c.byName[strings.ToUpper(name)] }

// checkAbout refuses a link of about that is none of the ten forms
// (ADR-0114, item 7). A link to a thing the database does not have is
// taken: a plan is written before the thing is built.
func (c *class) checkAbout(kids map[*child][]childRow) *Error {
	cv := c.designVar("about")
	if cv == nil || cv.child == nil {
		return nil
	}
	rows, given := kids[cv.child]
	if !given {
		return nil
	}
	for i, row := range rows {
		link := ""
		if len(row) > 0 && !row[0].IsBlank() {
			link = row[0].Str()
		}
		if _, ok := model.ParseDesignLink(link); !ok {
			e := hintf(CodeBadValue, "about", "the link "+strconv.Quote(link)+" at about["+strconv.Itoa(i)+"] is none of the forms a design record's link takes: "+model.DesignLinkForms,
				"a name has no slash and no colon; a link to a thing not built yet is taken")
			return e
		}
	}
	return nil
}

// designStates are the states get_app, get_class and get_table count
// the records in (ADR-0114, item 10): a withdrawn record no longer holds.
var designStates = []string{model.DesignProposed, model.DesignConfirmed, model.DesignToReview}

// DesignCounts answers how many design records are about an app, a class
// or a table in each of the states proposed, confirmed and to_review
// (ADR-0114, item 10): for an app every record of the app, for a class or
// a table those that link to it or to one of its parts. It answers nil to
// a caller who may not read the records, and in a database that has none
// of its own. what is DefinitionApp, DefinitionClass or DefinitionTable.
func (s *Store) DesignCounts(ctx context.Context, what, name string, opts ...Option) (map[string]int64, error) {
	// Reading a definition is open to every caller: one the engine would
	// not take is told no records, and is not refused.
	o, e := s.asked(ctx, opts, "")
	if e != nil {
		return nil, nil
	}
	s.cmu.RLock()
	c := s.designRecords()
	s.cmu.RUnlock()
	if c == nil {
		return nil, nil
	}
	if !s.readsDesign(c, o.principal) {
		return nil, nil
	}
	state := quote("state")
	var text string
	var args []any
	switch what {
	case DefinitionApp:
		app := c.leaves[c.leafIndex["APP"]].column
		text = "SELECT " + state + ", count(*) FROM " + quote(c.table) + " WHERE upper(" + quote(app) + ") = upper(CAST(? AS TEXT)) GROUP BY " + state
		args = []any{name}
	case DefinitionClass, DefinitionTable:
		ch := c.designVar("about").child
		link := what + ":" + name
		prefix := link + "/"
		value := quote(ch.leaves[0].column)
		text = "SELECT d." + state + ", count(DISTINCT d." + quote("id") + ") FROM " + quote(c.table) + " AS d JOIN " + quote(ch.table) + " AS k" +
			` ON k."doc_id" = d."id" AND k."version" = d."version"` +
			" WHERE upper(k." + value + ") = upper(CAST(? AS TEXT)) OR upper(substr(k." + value + ", 1, CAST(? AS INTEGER))) = upper(CAST(? AS TEXT)) GROUP BY d." + state
		args = []any{link, utf8.RuneCountInString(prefix), prefix}
	default:
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, text, args...)
	if err != nil {
		return nil, storageErr("count the design records", err)
	}
	defer rows.Close()
	out := make(map[string]int64, len(designStates))
	for _, st := range designStates {
		out[st] = 0
	}
	for rows.Next() {
		var st string
		var n int64
		if err := rows.Scan(&st, &n); err != nil {
			return nil, storageErr("count the design records", err)
		}
		if _, counted := out[st]; counted {
			out[st] = n
		}
	}
	if err := rows.Err(); err != nil {
		return nil, storageErr("count the design records", err)
	}
	return out, nil
}

// readsDesign reports whether the principal may read the records: the
// class's read rule, which names no value of a document, over a blank
// one. A content administrator sees a document of a class the engine
// brings as they see any other.
func (s *Store) readsDesign(c *class, p Principal) bool {
	if p.content() {
		return true
	}
	ev := s.reader()
	defer s.release(ev)
	ev.ctx = contextOf(p, s.now().Unix())
	row := &docRow{vals: make([]formula.Value, len(c.leaves))}
	for i := range row.vals {
		row.vals[i] = formula.Blank()
	}
	ok, _ := ev.may(c, ruleRead, row, &ev.ctx)
	return ok
}

// designChange is a new version of a class or a table, for the records
// about it (ADR-0114, item 11): its kind and name, the version, the
// definition it replaces (nil for one that is new) and the new one, and
// the app it belonged to and belongs to.
type designChange struct {
	what, name     string
	version        int
	before, after  []byte
	oldApp, newApp string
}

// reviewDesign sends to review every confirmed record a change is about,
// in the transaction that defines the versions (ADR-0114, item 11): the
// engine takes the transition review as itself, and writes into changes
// one line for each link whose thing changed. A record being worked on,
// proposed, is not looked at. The caller holds mu and cmu, inside the
// writer's transaction.
func (s *Store) reviewDesign(ctx context.Context, changes []designChange) error {
	c := s.designRecords()
	if c == nil || len(changes) == 0 {
		return nil
	}
	parsed := make([]parsedChange, len(changes))
	for i, ch := range changes {
		parsed[i] = parsedChange{designChange: ch, before: definitionParts(ch.before), after: definitionParts(ch.after)}
	}
	about := c.designVar("about").child
	value := quote(about.leaves[0].column)
	rows, err := s.writer.QueryContext(ctx, `SELECT d."id", k.`+value+" FROM "+quote(c.table)+" AS d JOIN "+quote(about.table)+" AS k"+
		` ON k."doc_id" = d."id" AND k."version" = d."version" WHERE d."state" = ? ORDER BY d."id", k."idx"`, model.DesignConfirmed)
	if err != nil {
		return storageErr("read the design records", err)
	}
	lines := map[string][]string{}
	var ids []string
	for rows.Next() {
		var id string
		var text sql.NullString
		if err := rows.Scan(&id, &text); err != nil {
			rows.Close()
			return storageErr("read the design records", err)
		}
		link, ok := model.ParseDesignLink(text.String)
		if !ok {
			continue
		}
		for _, ch := range parsed {
			line := ch.changed(link, text.String)
			if line == "" {
				continue
			}
			if _, seen := lines[id]; !seen {
				ids = append(ids, id)
			}
			lines[id] = append(lines[id], line)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return storageErr("read the design records", err)
	}
	if len(ids) == 0 {
		return nil
	}
	sort.Strings(ids)
	now := s.now()
	for _, id := range ids {
		if err := s.review(ctx, c, id, lines[id], changes, now); err != nil {
			return err
		}
	}
	return nil
}

// review writes the move of one record to review, as the engine, with
// what changed.
func (s *Store) review(ctx context.Context, c *class, id string, lines []string, changes []designChange, now time.Time) error {
	before, err := c.scanW(c.w.selectCurrent.QueryRowContext(ctx, id), false)
	if err != nil {
		return storageErr("read the design record "+id, err)
	}
	after := before.clone()
	if before.classVersion != c.cls.Version && before.classVersion != 0 {
		old := s.versions[designKey][before.classVersion]
		if old == nil {
			return errf(CodeStorage, "", "the design record %s was computed by version %d of %s, which the store does not have", id, before.classVersion, c.cls.Name)
		}
		if before, err = old.scanW(old.w.selectCurrent.QueryRowContext(ctx, id), false); err != nil {
			return storageErr("read the design record "+id+" under its class version", err)
		}
		after = c.adopted(old, before)
	}
	secs := now.Unix()
	actor := engineActor.ID
	after.classVersion = c.cls.Version
	after.version++
	after.life.Version, after.life.UpdatedAt, after.life.UpdatedBy = after.version, secs, actor
	from := after.state
	after.ended = stay{after.life.EnteredAt, after.life.EnteredBy, after.life.EnteredFrom}
	after.state, after.life.EnteredAt, after.life.EnteredBy, after.life.EnteredFrom = model.DesignToReview, secs, actor, from
	after.step(c, formula.LifeEvent{Kind: formula.LifeMoved, From: from, To: after.state, At: secs, By: actor})
	kids := map[*child][]childRow{}
	rows := make([]childRow, len(lines))
	for i, line := range lines {
		rows[i] = childRow{formula.Text(line)}
	}
	kids[c.designVar("changes").child] = rows
	s.actAs(engineActor)
	// The event of the move names the versions that sent it.
	said := make([]string, 0, len(changes))
	for _, ch := range changes {
		said = append(said, ch.what+" "+ch.name+" version "+strconv.Itoa(ch.version))
	}
	s.acting.reason = "defined " + strings.Join(said, ", ")
	ev := eventInfo{kind: EventTransition, name: model.DesignReview, from: from, to: after.state, origin: OriginCommand}
	return s.write(ctx, c, before, after, kids, secs, s.ids.next(now), actor, ev, "", "", businessDay(options{}, now))
}

// parsedChange is a change with its two definitions read into their
// parts.
type parsedChange struct {
	designChange
	before, after map[string]json.RawMessage
}

// definitionParts reads a definition's top members; nil for none.
func definitionParts(def []byte) map[string]json.RawMessage {
	if def == nil {
		return nil
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(def, &m) != nil {
		return nil
	}
	return m
}

// changed answers the line a record keeps when the change is a change of
// what the link names, "" when it is not (ADR-0114, item 11): the link as
// the record writes it, and the version. A thing new to the database
// changes no link but its app's: there was no version to compare with.
func (ch *parsedChange) changed(link model.DesignLink, written string) string {
	at := ": version " + strconv.Itoa(ch.version)
	if link.Kind == model.LinkApp {
		joined := ch.newApp != "" && strings.EqualFold(link.Name, ch.newApp) && !strings.EqualFold(ch.oldApp, ch.newApp)
		left := ch.oldApp != "" && strings.EqualFold(link.Name, ch.oldApp) && !strings.EqualFold(ch.oldApp, ch.newApp)
		switch {
		case joined:
			return written + ": " + ch.what + " " + ch.name + " joined, version " + strconv.Itoa(ch.version)
		case left:
			return written + ": " + ch.what + " " + ch.name + " left, version " + strconv.Itoa(ch.version)
		}
		return ""
	}
	if link.Kind != ch.what || !strings.EqualFold(link.Name, ch.name) || ch.before == nil {
		return ""
	}
	if link.Part == "" {
		return written + at
	}
	if differ(partOf(ch.before, link), partOf(ch.after, link)) {
		return written + at
	}
	return ""
}

// partOf is what of a definition a link to a part names, gathered so that
// two versions compare: a variable's entry and the lines of rights that
// name it; a state's being there, being final, its words and its lines of
// rights; a transition's entry, its line of access and the rules on it;
// the access block; the rules; a column's entry.
func partOf(def map[string]json.RawMessage, link model.DesignLink) map[string]any {
	out := map[string]any{}
	switch link.Part {
	case "access":
		out["access"] = jsonOf(def["access"])
	case "rules":
		out["rules"] = jsonOf(def["rules"])
	case "variables":
		out["entry"] = memberOf(decodedMap(def["variables"]), link.Item)
		rights := map[string]any{}
		for state, line := range decodedMap(def["rights"]) {
			if m, ok := line.(map[string]any); ok {
				if r := memberOf(m, link.Item); r != nil {
					rights[state] = r
				}
			}
		}
		out["rights"] = rights
	case "columns":
		out["entry"] = memberOf(decodedMap(def["columns"]), link.Item)
	case "states":
		states := decodedMap(def["states"])
		out["there"] = named(states["list"], link.Item)
		out["final"] = named(states["final"], link.Item)
		out["label"] = memberOf(mapOf(states["labels"]), link.Item)
		out["description"] = memberOf(mapOf(states["descriptions"]), link.Item)
		out["rights"] = memberOf(decodedMap(def["rights"]), link.Item)
	case "transitions":
		if list, ok := jsonOf(def["transitions"]).([]any); ok {
			for _, t := range list {
				if m, ok := t.(map[string]any); ok {
					if n, _ := m["name"].(string); strings.EqualFold(n, link.Item) {
						out["entry"] = m
					}
				}
			}
		}
		out["access"] = memberOf(mapOf(decodedMap(def["access"])["transition"]), link.Item)
		var on []any
		if list, ok := jsonOf(def["rules"]).([]any); ok {
			for _, r := range list {
				if m, ok := r.(map[string]any); ok {
					if when, _ := m["on"].(string); when == "transition" {
						if n, _ := m["name"].(string); strings.EqualFold(n, link.Item) {
							on = append(on, m)
						}
					}
				}
			}
		}
		out["rules"] = on
	}
	return out
}

func jsonOf(raw json.RawMessage) any {
	if raw == nil {
		return nil
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	return v
}

func decodedMap(raw json.RawMessage) map[string]any { return mapOf(jsonOf(raw)) }

func mapOf(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// member is the member of a map by its name in any case: names differ in
// more than case.
func memberOf(m map[string]any, name string) any {
	if v, ok := m[name]; ok {
		return v
	}
	for k, v := range m {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return nil
}

// named reports whether a list of names, or a single name, holds the name.
func named(v any, name string) bool {
	switch x := v.(type) {
	case string:
		return strings.EqualFold(x, name)
	case []any:
		for _, n := range x {
			if s, ok := n.(string); ok && strings.EqualFold(s, name) {
				return true
			}
		}
	}
	return false
}

func differ(a, b map[string]any) bool { return !reflect.DeepEqual(a, b) }

// ImportDesign is the kind of a thing of an import that is one design
// record of the package (ADR-0114, item 14), named by its id.
const ImportDesign = "design"

// recordsOf reads every record of the app, in every state, as it stands,
// in the order of their ids, for its package (ADR-0114, item 13). A
// database that has no records of its own has none to give.
func (s *Store) recordsOf(ctx context.Context, app string) ([]PackageDocument, error) {
	s.cmu.RLock()
	defer s.cmu.RUnlock()
	c := s.designRecords()
	if c == nil {
		return nil, nil
	}
	column := c.leaves[c.leafIndex["APP"]].column
	rows, err := s.db.QueryContext(ctx, `SELECT "id" FROM `+quote(c.table)+" WHERE upper("+quote(column)+`) = upper(CAST(? AS TEXT)) ORDER BY "id"`, app)
	if err != nil {
		return nil, storageErr("read the design records of "+app, err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, storageErr("read the design records of "+app, err)
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, storageErr("read the design records of "+app, err)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return s.documentsAre(ctx, c, ids, func([]formula.Value, []filePair) {})
}

// renamesOf are the numbered copies an import makes, or finds again from
// an earlier import, as links name them: the kind and the name in upper
// case, and the name the copy has.
func renamesOf(plan *ImportPreview) map[string]string {
	out := map[string]string{}
	for _, t := range plan.Things {
		if t.As != "" && (t.Kind == thingClass || t.Kind == thingTable) {
			out[t.Kind+":"+strings.ToUpper(t.Name)] = t.As
		}
	}
	return out
}

// withRenames is a record of the package with every link that names a
// thing the import makes a numbered copy of written with the copy's name
// (ADR-0114, item 9).
func withRenames(d PackageDocument, renames map[string]string) PackageDocument {
	links, ok := d.Values["about"].([]any)
	if !ok || len(renames) == 0 {
		return d
	}
	values := make(Values, len(d.Values))
	for k, v := range d.Values {
		values[k] = v
	}
	out := make([]any, len(links))
	for i, x := range links {
		out[i] = x
		text, ok := x.(string)
		if !ok {
			continue
		}
		if l, ok := model.ParseDesignLink(text); ok {
			if as, renamed := renames[l.Kind+":"+strings.ToUpper(l.Name)]; renamed {
				l.Name = as
				out[i] = l.String()
			}
		}
	}
	values["about"] = out
	d.Values = values
	return d
}

// planDesign names each record of the package and what the import does
// with it (ADR-0114, item 14): makes it new, leaves it unchanged, or
// gives the one of its id the package's version. A record the engine
// would refuse is refused, and so is every record of a package that
// comes to a database that keeps a DesignRecord of its own and has no
// records. The caller holds mu and cmu.
func (s *Store) planDesign(ctx context.Context, pkg *AppPackage, plan *ImportPreview) error {
	if len(pkg.Design) == 0 {
		return nil
	}
	c := s.designRecords()
	renames := renamesOf(plan)
	seen := map[string]bool{}
	for _, raw := range pkg.Design {
		d := withRenames(raw, renames)
		th := ImportThing{Kind: ImportDesign, Name: d.ID, Status: ImportNew}
		refuse := func(code, message string) {
			th.Status = ImportRefused
			th.Refusals = model.Diagnostics{{Code: code, Path: "/design/" + d.ID, Pos: -1, Message: message}}
		}
		switch {
		case c == nil:
			refuse(model.CodeNotSupported, "this database keeps a "+model.DesignRecordClass+" of its own, and takes no design records")
		case seen[d.ID]:
			refuse(model.CodeDuplicate, "the package holds the design record "+d.ID+" twice")
		default:
			if _, kids, e := c.importedRow(d, s.limits); e != nil {
				refuse(e.Code, "the design record "+d.ID+": "+e.Message)
			} else if e := c.checkAbout(kids); e != nil {
				refuse(e.Code, "the design record "+d.ID+": "+e.Message)
			} else if held, err := s.recordAsItStands(ctx, c, d.ID); err != nil {
				return err
			} else if held != nil {
				th.Status, th.Version = ImportVersion, int(held.Version)+1
				if held.State == d.State && sameJSON(held.Values, d.Values) {
					th.Status, th.Version = ImportUnchanged, int(held.Version)
				}
			}
		}
		seen[d.ID] = true
		plan.Things = append(plan.Things, th)
	}
	return nil
}

// recordAsItStands is the record of the id as the database holds it,
// in the shape a package keeps; nil when it holds none.
func (s *Store) recordAsItStands(ctx context.Context, c *class, id string) (*Document, error) {
	row, err := c.scanW(c.w.selectCurrent.QueryRowContext(ctx, id), false)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, storageErr("read the design record "+id, err)
	}
	docs, err := s.documentsAre(ctx, c, []string{id}, func([]formula.Value, []filePair) {})
	if err != nil {
		return nil, err
	}
	return &Document{ID: id, State: docs[0].State, Version: row.version, Values: docs[0].Values}, nil
}

// sameJSON reports whether two sets of values say the same, as JSON.
func sameJSON(a, b Values) bool {
	var x, y any
	ja, err1 := json.Marshal(a)
	jb, err2 := json.Marshal(b)
	if err1 != nil || err2 != nil || json.Unmarshal(ja, &x) != nil || json.Unmarshal(jb, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// importDesign writes the package's records as planned, after its
// definitions and in the same transaction (ADR-0114, item 14): a new one
// as it stands, with its id and its state, and one whose id the database
// holds as its next version; the one event of each is imported, and its
// reason names the package. A record the database holds and the package
// lacks is kept. The caller holds mu and cmu.
func (s *Store) importDesign(ctx context.Context, pkg *AppPackage, plan *ImportPreview, o options, hash string) error {
	c := s.designRecords()
	if c == nil || len(pkg.Design) == 0 {
		return nil
	}
	status := map[string]string{}
	for _, t := range plan.Things {
		if t.Kind == ImportDesign {
			status[t.Name] = t.Status
		}
	}
	renames := renamesOf(plan)
	// Its views are made again, for them to take an import for an entry
	// into a state as a creation is, as for a class's documents.
	for _, ddl := range append(c.dropViewDDL(), c.viewDDL()...) {
		if err := s.makes(ctx, s.writer, ddl); err != nil {
			return storageErr("make the views of "+c.cls.Name+" again", err)
		}
	}
	now := s.now()
	secs := now.Unix()
	actor, day := o.principal.ID, businessDay(o, now)
	for _, raw := range pkg.Design {
		d := withRenames(raw, renames)
		if st := status[d.ID]; st != ImportNew && st != ImportVersion {
			continue
		}
		row, kids, e := c.importedRow(d, s.limits)
		if e != nil {
			e.Variable = "design/" + d.ID + "/" + e.Variable
			return e
		}
		var before *docRow
		if status[d.ID] == ImportVersion {
			var err error
			if before, err = c.scanW(c.w.selectCurrent.QueryRowContext(ctx, d.ID), false); err != nil {
				return storageErr("read the design record "+d.ID, err)
			}
			row.version = before.version + 1
			row.life = before.life
			row.life.Version, row.life.UpdatedAt, row.life.UpdatedBy = row.version, secs, actor
			if row.state != before.state {
				row.life.EnteredAt, row.life.EnteredBy, row.life.EnteredFrom = secs, actor, before.state
			}
			// Every list is written as the package says it.
			for _, ch := range c.children {
				if _, given := kids[ch]; !given {
					kids[ch] = nil
				}
			}
		} else {
			row.life = formula.Life{Version: 1, CreatedAt: secs, UpdatedAt: secs, EnteredAt: secs, CreatedBy: actor, UpdatedBy: actor, EnteredBy: actor}
		}
		s.actAs(o.principal)
		from := "imported from the package " + hash
		if d.CreatedBy != "" {
			from += "; created by " + d.CreatedBy
		}
		from += " at " + time.Unix(d.CreatedAt, 0).UTC().Format(time.RFC3339)
		s.acting.reason = from
		ev := eventInfo{kind: EventImported, to: row.state, origin: OriginCommand}
		if before != nil {
			ev.from = before.state
		}
		if err := s.write(ctx, c, before, row, kids, secs, s.ids.next(now), actor, ev, "", "", day); err != nil {
			return err
		}
	}
	return nil
}
