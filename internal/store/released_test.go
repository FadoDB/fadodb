package store

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/model"
)

// The databases of every release (testdata/released): each was written
// by a released program, built from its tag, which played one story on
// it through its own commands and then answered what the database
// holds (scripts/released.sh). This engine opens each one and is held
// to it:
//
//   - every row of every table the database had is there, with every
//     value it had, and so every seal of the log, byte for byte;
//   - the check of the log passes, and says from where the log is sealed;
//   - opening the database a second time changes nothing;
//   - every question the released program answered is answered the
//     same: every document, each version it had, every event, the rows
//     of the tables, the definitions, the users and the queue. What
//     this engine says more is let through; what it says less, or
//     otherwise, fails, unless it is named below with the record that
//     decided it;
//   - the database takes new work, and its log checks again.
//
// A database in a file is opened on every system. One on Postgres is
// opened where the store's tests run on Postgres (ADR-0104, item 8).
func TestTheDatabasesOfEveryRelease(t *testing.T) {
	names, err := filepath.Glob(filepath.Join("testdata", "released", "*.answers.json.gz"))
	if err != nil {
		t.Fatal(err)
	}
	on := "file"
	if testPath != nil {
		on = "postgres"
	}
	var ran []string
	for _, name := range names {
		said := releasedAnswers(t, name)
		if said.On != on {
			continue
		}
		ran = append(ran, said.Release)
		// Each database is its own, so they are opened at the same time.
		t.Run(said.Release, func(t *testing.T) {
			t.Parallel()
			said.opens(t, strings.TrimSuffix(name, ".answers.json.gz"))
		})
	}
	// A folder that lost its databases would pass, with nothing opened.
	want := releasedOn[on]
	sort.Strings(ran)
	if !reflect.DeepEqual(ran, want) {
		t.Fatalf("the databases of the releases, on %s: opened %v, and the releases that wrote one are %v", on, ran, want)
	}
}

// A record that takes a name for the engine, a namespace of actions, a
// schema, a class, a table, an app, a state, takes it from then on. A
// database that a release before it wrote may hold a thing of its own
// under that name: it is opened all the same, the thing is the
// database's as it was, and the engine's own of that name is left out
// of that database and of no other (ADR-0150, item 2; ADR-0092, item 7;
// ADR-0113 and ADR-0118, "A database that had the name").
//
// Each database here (testdata/released/names) was written by a release
// that still took the definition, and holds one such thing
// (scripts/released.sh TAG names), with what that release answered about
// it. This engine is held to each as to the database of a release: every
// row as it was, a second opening that changes nothing, every answer as
// the release gave it; and then to what the name means in it.
func TestADatabaseKeepsANameALaterReleaseTook(t *testing.T) {
	ctx := context.Background()
	// ask answers a command as olga, and says it when the answer does not
	// hold a text.
	type asks func(command, object, holds string) []byte
	refused := func(t *testing.T, s *Store, olga Principal, command, object, code string) {
		t.Helper()
		answer, err := execCommand(ctx, s, olga, command, []byte(object))
		if err == nil || !strings.Contains(err.Error(), code) {
			t.Errorf("%s %s is to be refused with %s: %v %s", command, object, code, err, answer)
		}
	}
	ran := 0
	for _, c := range []struct {
		database string
		took     string
		// more is what the name means in this database, beyond the
		// answers: the thing works, and the engine's own is left out.
		more func(t *testing.T, s *Store, olga Principal, ask asks, sent *releasedSent)
	}{
		{"v0.10.0.action-notify", "the namespace notify of actions, for the six that tell people (ADR-0118, v0.11.0)",
			func(t *testing.T, s *Store, olga Principal, ask asks, sent *releasedSent) {
				// The database's own notify.mail stands, and the engine's
				// of that name is left out; the five others are there.
				list := ask("list_actions", `{}`, `"Mail the desk"`)
				if n := bytes.Count(list, []byte(`"name":"notify.mail"`)); n != 1 || bytes.Contains(list, []byte(`"Send mail"`)) {
					t.Errorf("the database has an action notify.mail of its own, and the catalogue lists %d, or the engine's: %s", n, list)
				}
				for _, channel := range []string{"sms", "slack", "teams", "chat", "push"} {
					if !bytes.Contains(list, []byte(`"name":"notify.`+channel+`"`)) {
						t.Errorf("the engine's notify.%s is not in the catalogue: %s", channel, list)
					}
				}
				ask("get_action", `{"name": "notify.mail"}`, `"Mail the desk"`)
				// A rule that names the two runs them: the note is sent,
				// the requests go out as the definitions say, and what
				// came back is written into the note.
				ask("transition", `{"class": "Note", "id": "N-2", "transition": "send"}`, `"state":"sent"`)
				ask("drain", `{}`, `"attempted":2`)
				ask("get", `{"class": "Note", "id": "N-2"}`, `"told":200`)
				events := ask("events", `{"class": "Note", "id": "N-2"}`, `"action_run"`)
				if n := bytes.Count(events, []byte(`"kind":"action_run"`)); n != 2 || bytes.Contains(events, []byte(`"action_failed"`)) {
					t.Errorf("the rule of the note ran %d of its 2 actions: %s", n, events)
				}
				if got := sent.all(); !reflect.DeepEqual(got, []string{
					`POST https://elsewhere.acme.example/team {"text":"The depot closes at four."}`,
					`POST https://elsewhere.acme.example/desk {"desk":"front","line":"The depot closes at four."}`}) {
					t.Errorf("the two actions sent: %q", got)
				}
				// The next version of an action the database holds there
				// is taken; a name of the namespace it does not hold is
				// the engine's, as in any database.
				ask("define_action", `{"definition": {"name": "notify.send", "label": "Tell the whole team", "params": {"where": {"type": "text"}, "text": {"type": "text"}},
					"returns": {"status": {"type": "number"}}, "request": {"method": "POST", "url": "where", "body": {"text": "text"}}, "result": {"status": "STATUS"}}}`, `"version":2`)
				refused(t, s, olga, "define_action", `{"definition": {"name": "notify.page", "params": {"where": {"type": "text"}}, "request": {"method": "POST", "url": "where"}}}`, "reserved_name")
				refused(t, s, olga, "define_action", `{"definition": {"name": "notify.sms", "params": {"where": {"type": "text"}}, "request": {"method": "POST", "url": "where"}}}`, "reserved_name")
				refused(t, s, olga, "get_action", `{"name": "notify.sms"}`, "unknown_action")
			}},
		{"v0.10.0.schema-image", "the schema Image, for a picture (ADR-0113, v0.11.0)",
			func(t *testing.T, s *Store, olga Principal, ask asks, _ *releasedSent) {
				// The schema is the database's, listed once, after the
				// nine the engine brings here.
				list := ask("list_schemas", `{}`, `"File","Image"]`)
				if n := bytes.Count(list, []byte(`"Image"`)); n != 1 {
					t.Errorf("the schemas list Image %d times: %s", n, list)
				}
				if sch, ok := s.schemas.Lookup(model.ImageSchema); !ok || sch.Predefined || !s.ownImage {
					t.Errorf("the schema Image of this database is to be its own")
				}
				// An object of it is what the database's schema says, and
				// not a picture: it takes its own fields and no file.
				ask("create", `{"class": "Card", "id": "C-3", "values": {"front": {"url": "https://acme.example/e.png", "caption": "A third", "stars": 5}}}`, `"best":true`)
				refused(t, s, olga, "create", `{"class": "Card", "id": "C-4", "values": {"front": {"file": {"hash": "00", "name": "a.png"}, "alt": "A picture"}}}`, "unknown")
				// A picture put here is a file, as before the engine had
				// the schema.
				picture, err := os.ReadFile(filepath.Join("testdata", "blue-purple-pink.lossy.webp"))
				if err != nil {
					t.Fatal(err)
				}
				fact, err := s.PutBlob(ctx, "front.webp", "", bytes.NewReader(picture))
				if err != nil {
					t.Fatal(err)
				}
				if _, err := s.Set(ctx, "Card", "C-1", Values{"scan": fact}, As(olga)); err != nil {
					t.Errorf("a picture put as a file: %v", err)
				}
				ask("get", `{"class": "Card", "id": "C-1"}`, `"name":"front.webp"`)
				// The schema is defined again as any schema of the database
				// is: the same words change nothing, and other words wait
				// while a class uses it, which is the rule for every
				// schema and no refusal of the name. A new class takes it.
				ask("define_schema", `{"definition": {"name": "Image", "fields": {"url": "text", "caption": "text", "stars": "int"}, "presentation": {"title": "caption", "subtitle": "url"}}}`, `"version":1`)
				refused(t, s, olga, "define_schema", `{"definition": {"name": "Image", "fields": {"url": "text", "caption": "text", "stars": "int", "credit": "text"}}}`, "the class Card uses the schema Image")
				ask("define_class", `{"definition": {"name": "Poster", "variables": {"face": {"type": "object", "schema": "Image"}},
					"states": {"initial": "open", "list": ["open", "done"], "final": ["done"]}, "transitions": [{"name": "finish", "from": "open", "to": "done"}],
					"access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}}`, `"Poster"`)
				ask("create", `{"class": "Poster", "id": "P-1", "values": {"face": {"url": "https://acme.example/p.png", "stars": 1}}}`, `"url":"https://acme.example/p.png"`)
			}},
		{"v0.10.0.class-designrecord", "the class DesignRecord, for the design records of an app (ADR-0114, v0.11.0)",
			func(t *testing.T, s *Store, olga Principal, ask asks, _ *releasedSent) {
				ask("create", `{"class": "DesignRecord", "id": "D-2", "values": {"what": "Another record of our own."}}`, `"Another record of our own."`)
			}},
		{"v0.10.0.table-designrecord", "the name DesignRecord, here of a table: the engine brings its class of that name to a database that has neither a class nor a table of it (ADR-0114, item 16)",
			func(t *testing.T, s *Store, olga Principal, ask asks, _ *releasedSent) {
				ask("import_rows", `{"table": "DesignRecord", "rows": [{"code": "b", "what": "Another record of our own."}]}`, `"imported":1`)
				if list := ask("list_classes", `{}`, `"Substitution"`); bytes.Contains(list, []byte(`"DesignRecord"`)) {
					t.Errorf("the class DesignRecord is to be left out of a database with a table of that name: %s", list)
				}
			}},
		{"v0.10.0.class-systemdocuments", "the name of the system table SystemDocuments, here of a class (ADR-0135, v0.11.0)",
			func(t *testing.T, s *Store, olga Principal, ask asks, _ *releasedSent) {
				ask("transition", `{"class": "SystemDocuments", "id": "S-1", "transition": "finish"}`, `"state":"done"`)
				if list := ask("list_tables", `{}`, `"SystemClasses"`); bytes.Contains(list, []byte(`"SystemDocuments"`)) {
					t.Errorf("the system table SystemDocuments is to be left out of a database with a class of that name: %s", list)
				}
			}},
		{"v0.10.0.table-systemdocuments", "the name of the system table SystemDocuments, here of a table (ADR-0135, v0.11.0)",
			func(t *testing.T, s *Store, olga Principal, ask asks, _ *releasedSent) {
				ask("import_rows", `{"table": "SystemDocuments", "rows": [{"code": "b", "what": "Another paper."}]}`, `"imported":1`)
				ask("table_rows", `{"table": "SystemDocuments"}`, `"what":"Another paper."`)
			}},
		{"v0.7.0.guard-table", "no name: a guard that looks in a table, which v0.7.0 took and every release from v0.8.0 on refuses in a new definition (ADR-0078)",
			func(t *testing.T, s *Store, olga Principal, ask asks, _ *releasedSent) {
				// The guard still decides as it did, by what the table holds.
				ask("transition", `{"class": "Deal", "id": "D-2", "transition": "finish"}`, `"state":"done"`)
				refused(t, s, olga, "transition", `{"class": "Deal", "id": "D-3", "transition": "finish"}`, "guard_false")
				refused(t, s, olga, "define_class", `{"definition": {"name": "Deal2", "variables": {"code": {"type": "text"}}, "states": {"initial": "open", "list": ["open", "done"], "final": ["done"]},
					"transitions": [{"name": "finish", "from": "open", "to": "done", "guard": "NOT ISBLANK(LOOKUP(Rates, what, code = THIS.code))"}],
					"access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}}`, "not_allowed")
			}},
		{"v0.7.0.class-systemapps", "the name of the system table SystemApps, here of a class (ADR-0092, v0.8.0)",
			func(t *testing.T, s *Store, olga Principal, ask asks, _ *releasedSent) {
				ask("transition", `{"class": "SystemApps", "id": "S-1", "transition": "finish"}`, `"state":"done"`)
				if list := ask("list_tables", `{}`, `"SystemClasses"`); bytes.Contains(list, []byte(`"SystemApps"`)) {
					t.Errorf("the system table SystemApps is to be left out of a database with a class of that name: %s", list)
				}
			}},
		{"v0.7.0.table-systemusers", "the name of the system table SystemUsers, here of a table (ADR-0092, v0.8.0)",
			func(t *testing.T, s *Store, olga Principal, ask asks, _ *releasedSent) {
				ask("import_rows", `{"table": "SystemUsers", "rows": [{"login": "ben", "desk": "7"}]}`, `"imported":1`)
				ask("table_rows", `{"table": "SystemUsers"}`, `"desk":"7"`)
			}},
		{"v0.7.0.app-system", "the app System, the engine's own (ADR-0092, v0.8.0)",
			func(t *testing.T, s *Store, olga Principal, ask asks, _ *releasedSent) {
				ask("get_app", `{"name": "System"}`, `"The system department"`)
				ask("transition", `{"class": "Ticket", "id": "T-1", "transition": "finish"}`, `"state":"done"`)
			}},
		{"v0.10.0.state-start", "the word start, for where a document is before it is made, and the names create and save of the moves every class has (ADR-0131, after v0.11.0)",
			func(t *testing.T, s *Store, olga Principal, ask asks, _ *releasedSent) {
				ask("transition", `{"class": "Run", "id": "R-2", "transition": "create"}`, `"state":"open"`)
				ask("transition", `{"class": "Run", "id": "R-2", "transition": "save", "values": {"what": "saved"}}`, `"what":"saved"`)
				ask("create", `{"class": "Run", "id": "R-3", "values": {"what": "a third"}}`, `"state":"start"`)
			}},
		// A class or a table with the name of a table of the engine's own
		// that a later release added (ADR-0152). The engine's table
		// cannot be left out, so what SQL reads of the class or the
		// table moves to a second name, and everything else is as it
		// was.
		{"v0.10.0.class-fado-usage", "the name fado_usage, of the table that keeps what the counted connections used (v0.11.0), here of a class (ADR-0152)",
			func(t *testing.T, s *Store, olga Principal, ask asks, _ *releasedSent) {
				secondNamesOf(t, s, olga, []string{"fado_usage", "fado_usage_history", "fado_usage_events", "fado_usage_actions", "fado_usage_states"}, "fado_usage")
				ask("create", `{"class": "fado_usage", "id": "U-2", "values": {"what": "And its gates."}}`, `"state":"open"`)
				ask("transition", `{"class": "fado_usage", "id": "U-2", "transition": "finish"}`, `"state":"done"`)
				ask("query", `{"class": "fado_usage", "where": "state = \"done\""}`, `"U-2"`)
				ask("flow", `{"class": "fado_usage"}`, `"finish"`)
				// The engine's own table of that name is in place and
				// answers: nothing was used, and the command says so.
				ask("usage", `{}`, `"calls":0`)
				heldClass(t, s, olga, ask, "fado_usage")
			}},
		{"v0.10.0.table-fado-told", "the name fado_told, of the table that keeps whom an action told (v0.11.0), here of a table (ADR-0152)",
			func(t *testing.T, s *Store, olga Principal, ask asks, _ *releasedSent) {
				secondNamesOf(t, s, olga, []string{"fado_told"}, "fado_told")
				ask("import_rows", `{"table": "fado_told", "rows": [{"code": "b", "what": "And what the guitar told."}]}`, `"imported":1`)
				ask("table_rows", `{"table": "fado_told"}`, `"what":"And what the guitar told."`)
				ask("row_history", `{"table": "fado_told", "key": {"code": "b"}}`, `"And what the guitar told."`)
				// A class reads the table by its name, as any table.
				ask("define_class", `{"definition": {"name": "Song", "variables": {"code": {"type": "text"}, "told": {"formula": "LOOKUP(fado_told, what, code = THIS.code)"}},
					"states": {"initial": "open", "list": ["open"]}, "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}}`, `"Song"`)
				ask("create", `{"class": "Song", "id": "S-1", "values": {"code": "a"}}`, `"told":"What the fado singer told."`)
				// The next version of the table is taken; a new table under
				// the beginning is not.
				ask("define_table", `{"definition": {"name": "fado_told", "columns": {"code": "text", "what": "text", "when": "date"}, "key": ["code"], "access": {"read": "TRUE", "write": "TRUE"}}}`, `"version":2`)
				if out, err := s.SQL(ctx, `SELECT "code", "when" FROM "fado_told$" ORDER BY "code"`, nil, As(olga)); s.sqlAsked() && (err != nil || len(out.Rows) != 2) {
					t.Errorf("the next version of the table under its second name: %v %+v", err, out)
				}
				refused(t, s, olga, "define_table", `{"definition": {"name": "fado_sung", "columns": {"code": "text"}, "key": ["code"], "access": {"read": "TRUE", "write": "TRUE"}}}`, "reserved_name")
			}},
		{"v0.7.0.class-fado-comments", "the name fado_comments, of the table that keeps the comments (v0.8.0), here of a class, from the first release whose databases are brought up (ADR-0152)",
			func(t *testing.T, s *Store, olga Principal, ask asks, _ *releasedSent) {
				secondNamesOf(t, s, olga, []string{"fado_comments", "fado_comments_history", "fado_comments_events", "fado_comments_actions", "fado_comments_states"}, "fado_comments")
				ask("transition", `{"class": "fado_comments", "id": "C-2", "transition": "finish"}`, `"state":"done"`)
				// The engine's own table of that name is in place: a
				// comment is written on a document of the class, and read.
				ask("comment", `{"class": "fado_comments", "id": "C-1", "text": "Kept, and commented."}`, `"Kept, and commented."`)
				ask("comments", `{"class": "fado_comments", "id": "C-1"}`, `"Kept, and commented."`)
				heldClass(t, s, olga, ask, "fado_comments")
			}},
		{"v0.7.0.table-fado-passkeys", "the name fado_passkeys, of the table that keeps the passkeys (v0.8.0), here of a table (ADR-0152)",
			func(t *testing.T, s *Store, olga Principal, ask asks, _ *releasedSent) {
				secondNamesOf(t, s, olga, []string{"fado_passkeys"}, "fado_passkeys")
				ask("delete_rows", `{"table": "fado_passkeys", "keys": [{"code": "b"}]}`, `"deleted":1`)
				ask("table_rows", `{"table": "fado_passkeys"}`, `"The key in which the fado is sung."`)
				// The engine's own table of that name answers: olga has no
				// passkey.
				ask("list_passkeys", `{"user": "olga"}`, `"passkeys":[]`)
			}},
		{"v0.10.0.class-fado-images", "the name fado_images, of the table that keeps what the server measured of each picture (ADR-0113, v0.11.0), here of a class (ADR-0152)",
			func(t *testing.T, s *Store, olga Principal, ask asks, _ *releasedSent) {
				secondNamesOf(t, s, olga, []string{"fado_images", "fado_images_history", "fado_images_events", "fado_images_actions", "fado_images_states"}, "fado_images")
				// Pictures work: the engine's table is in place, and the
				// server measures one that a class of today holds.
				ask("define_class", `{"definition": {"name": "Poster", "variables": {"face": {"type": "object", "schema": "Image"}},
					"states": {"initial": "open", "list": ["open", "done"], "final": ["done"]}, "transitions": [{"name": "finish", "from": "open", "to": "done"}],
					"access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}}`, `"Poster"`)
				picture, err := os.ReadFile(filepath.Join("testdata", "blue-purple-pink.lossy.webp"))
				if err != nil {
					t.Fatal(err)
				}
				fact, err := s.PutBlob(ctx, "face.webp", "", bytes.NewReader(picture))
				if err != nil {
					t.Fatal(err)
				}
				doc, err := s.Create(ctx, "Poster", Values{"face": map[string]any{"file": fact, "alt": "The singer under the lamp"}}, As(olga), WithID("P-1"))
				if err != nil {
					t.Fatalf("a picture in a database whose class has the name of the engine's table of pictures: %v", err)
				}
				if face, _ := doc.Values["face"].(map[string]any); fmt.Sprintf("%v %v", face["width"], face["height"]) != "150 100" {
					t.Errorf("the server is to measure the picture, 150 by 100: %+v", doc.Values["face"])
				}
				ask("create", `{"class": "fado_images", "id": "I-2", "values": {"what": "And the guitar."}}`, `"state":"open"`)
				heldClass(t, s, olga, ask, "fado_images")
			}},
		{"v0.10.0.class-fado-usage-counts", "the names fado_usage and fado_usage_counts, of two tables of the engine's (v0.11.0), here of a class and of the view of its list (ADR-0152)",
			func(t *testing.T, s *Store, olga Principal, ask asks, _ *releasedSent) {
				secondNamesOf(t, s, olga, []string{"fado_usage", "fado_usage_history", "fado_usage_events", "fado_usage_actions", "fado_usage_states", "fado_usage_counts", "fado_usage_counts_history"}, "fado_usage", "fado_usage_counts")
				if out, err := s.SQL(ctx, `SELECT "ramp", "times" FROM "fado_usage_counts$" WHERE "doc_id" = 'U-1' ORDER BY "idx"`, nil, As(olga)); s.sqlAsked() && (err != nil || len(out.Rows) != 3) {
					t.Errorf("the lines of U-1 under the second name of their view: %v %+v", err, out)
				}
				ask("set", `{"class": "fado_usage", "id": "U-1", "values": {"counts": [{"ramp": "west", "times": 2}]}}`, `"ramp":"west"`)
				ask("history", `{"class": "fado_usage", "id": "U-1"}`, `"ramp":"east"`)
				ask("usage", `{}`, `"calls":0`)
				heldClass(t, s, olga, ask, "fado_usage")
			}},
		{"v0.10.0.class-fado", "no name: a class named Fado, whose own view meets nothing, and the view of whose list usage has the name of the engine's table fado_usage (v0.11.0; ADR-0152)",
			func(t *testing.T, s *Store, olga Principal, ask asks, _ *releasedSent) {
				secondNamesOf(t, s, olga, []string{"Fado_history", "Fado_events", "Fado_actions", "Fado_states", "Fado_usage", "Fado_usage_history"}, "fado_usage")
				// The class's own view does not begin as the engine's names
				// do, and keeps its name.
				if out, err := s.SQL(ctx, `SELECT "id" FROM "Fado" ORDER BY "id"`, nil, As(olga)); s.sqlAsked() && (err != nil || len(out.Rows) != 2) {
					t.Errorf("the class Fado under its own name: %v %+v", err, out)
				}
				ask("set", `{"class": "Fado", "id": "F-1", "values": {"usage": [{"house": "a third", "nights": 1}]}}`, `"house":"a third"`)
				ask("usage", `{}`, `"calls":0`)
				heldClass(t, s, olga, ask, "Fado")
			}},
	} {
		stem := filepath.Join("testdata", "released", "names", c.database)
		if testPath != nil {
			// On Postgres, the cases a release wrote there.
			stem += ".postgres"
			if _, err := os.Stat(stem + ".sql.gz"); err != nil {
				continue
			}
		}
		ran++
		t.Run(c.database, func(t *testing.T) {
			t.Parallel()
			said := releasedAnswers(t, stem+".answers.json.gz")
			path := filepath.Join(t.TempDir(), "names.fado")
			if testPath != nil {
				releasedOnPostgres(t, stem+".sql.gz", path)
			} else {
				releasedFile(t, stem+".fado.gz", path)
			}
			was := releasedRowsOf(t, path)
			// The clock stands where the release answered, no worker runs,
			// and a request the database sends is taken and answered here.
			at := time.Unix(said.At, 0)
			sent := &releasedSent{}
			o := Options{Users: true, Outbox: OutboxOptions{Manual: true}, Outbound: sent, Now: func() time.Time { return at }}
			if testPath != nil && testReader != nil {
				o.SQLReader = testReader()
			}
			s, err := Open(path, o)
			if err != nil {
				t.Fatalf("a later release took %s, and the database that held one of its own does not open: %v", c.took, err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			is := releasedRowsOf(t, path)
			layout := releasedLayoutMark(t, path)
			for _, lost := range was.lostIn(is) {
				t.Error(lost)
			}
			if s, err = Open(path, o); err != nil {
				t.Fatal(err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			if again := releasedRowsOf(t, path); !reflect.DeepEqual(is, again) {
				t.Fatalf("opening the database a second time changed it: %s", is.differs(again))
			}
			if again := releasedLayoutMark(t, path); again != layout {
				t.Fatalf("opening the database a second time wrote to its layout: the mark was %d and is %d", layout, again)
			}
			if s, err = Open(path, o); err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			said.asksAgain(t, s)
			olga, ok := s.releasedCaller("olga")
			if !ok {
				t.Fatal("the database has no olga")
			}
			ask := func(command, object, holds string) []byte {
				t.Helper()
				answer, err := execCommand(ctx, s, olga, command, []byte(object))
				if err != nil || !bytes.Contains(answer, []byte(holds)) {
					t.Errorf("%s %s: the answer is to hold %s: %v %s", command, object, holds, err, answer)
				}
				return answer
			}
			// The engine's own of every name this database did not take
			// is here, as in any database.
			if !strings.HasSuffix(c.database, "action-notify") {
				ask("list_actions", `{}`, `"label":"Send mail"`)
				refused(t, s, olga, "define_action", `{"definition": {"name": "notify.send", "params": {"where": {"type": "text"}}, "request": {"method": "POST", "url": "where"}}}`, "reserved_name")
			}
			if !strings.HasSuffix(c.database, "schema-image") {
				if sch, ok := s.schemas.Lookup(model.ImageSchema); !ok || !sch.Predefined || s.ownImage {
					t.Errorf("the schema Image of this database is to be the engine's")
				}
				refused(t, s, olga, "define_schema", `{"definition": {"name": "Image", "fields": {"url": "text"}}}`, "reserved_name")
			}
			c.more(t, s, olga, ask, sent)
			check, err := s.checkLog(ctx)
			if err != nil || len(check.Faults) > 0 {
				t.Errorf("the check of the log: %v %+v", err, check)
			}
		})
	}
	// A folder that lost its databases would pass, with nothing opened.
	if want := map[bool]int{false: 18, true: 3}[testPath != nil]; ran != want {
		t.Fatalf("the databases of the taken names: %d were opened, and %d are kept", ran, want)
	}
}

// sqlAsked says whether this store answers the sql command: always in a
// file, and on Postgres where the test was given a reader.
func (s *Store) sqlAsked() bool { return !s.be.postgres || s.readerDB != nil }

// secondNamesOf holds a database that kept a class or a table under a name
// beginning as the engine's own names do to ADR-0152: SQL reads each of
// its views under the second name and not under the first, whose
// refusal says the second; no view is left under the beginning; and
// each table of the engine's that has one of the names is a table.
func secondNamesOf(t *testing.T, s *Store, olga Principal, views []string, tables ...string) {
	t.Helper()
	ctx := context.Background()
	if s.sqlAsked() {
		for _, view := range views {
			if _, err := s.SQL(ctx, `SELECT * FROM "`+view+`$"`, nil, As(olga)); err != nil {
				t.Errorf("SQL is to read the view %s under its second name: %v", view, err)
			}
			_, err := s.SQL(ctx, `SELECT * FROM "`+view+`"`, nil, As(olga))
			if err == nil || !strings.Contains(err.Error(), view+` is read as "`+view+`$"`) {
				t.Errorf("SQL is not to read %s under its first name, and the refusal is to say the second: %v", view, err)
			}
		}
	}
	kinds := map[string]string{}
	rows, err := s.writer.QueryContext(ctx, "SELECT name, type FROM "+s.be.objects()+" WHERE type IN ('table', 'view')")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name, kind string
		if err := rows.Scan(&name, &kind); err != nil {
			t.Fatal(err)
		}
		kinds[name] = kind
		if kind == "view" && model.EnginesName(name) && !strings.HasSuffix(name, model.SecondNameMark) {
			t.Errorf("the view %s stands under the engine's beginning", name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, view := range views {
		if kinds[view+"$"] != "view" {
			t.Errorf("the view %s$ is not there: %q", view, kinds[view+"$"])
		}
	}
	for _, table := range tables {
		if kinds[table] != "table" {
			t.Errorf("the engine's own %s is to be a table, and is %q", table, kinds[table])
		}
	}
}

// heldClass holds the class a database kept under the engine's
// beginning to the rest of ADR-0152: its next version is taken, and a
// new class and a new table under the beginning are refused.
func heldClass(t *testing.T, s *Store, olga Principal, ask func(command, object, holds string) []byte, name string) {
	t.Helper()
	ctx := context.Background()
	def, err := execCommand(ctx, s, olga, "get_class", []byte(`{"name": "`+name+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Class struct {
			Definition map[string]any `json:"definition"`
		} `json:"class"`
	}
	if err := json.Unmarshal(def, &got); err != nil || got.Class.Definition == nil {
		t.Fatalf("the definition of %s: %v %s", name, err, def)
	}
	vars, _ := got.Class.Definition["variables"].(map[string]any)
	vars["added"] = map[string]any{"type": "text"}
	delete(got.Class.Definition, "version")
	next, err := json.Marshal(map[string]any{"definition": got.Class.Definition})
	if err != nil {
		t.Fatal(err)
	}
	ask("define_class", string(next), `"version":2`)
	ask("query", `{"class": "`+name+`"}`, `"id"`)
	if s.sqlAsked() && model.EnginesName(name) {
		if _, err := s.SQL(ctx, `SELECT "added" FROM "`+name+`$"`, nil, As(olga)); err != nil {
			t.Errorf("the next version of %s under its second name: %v", name, err)
		}
	}
	for command, object := range map[string]string{
		"define_class": `{"definition": {"name": "fado_sung", "variables": {"what": {"type": "text"}}, "states": {"initial": "open", "list": ["open"]}, "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}}`,
		"define_table": `{"definition": {"name": "Fado_Sung", "columns": {"code": "text"}, "key": ["code"], "access": {"read": "TRUE", "write": "TRUE"}}}`,
	} {
		answer, err := execCommand(ctx, s, olga, command, []byte(object))
		if err == nil || !strings.Contains(err.Error(), "reserved_name") {
			t.Errorf("%s under the engine's beginning is to be refused with reserved_name: %v %s", command, err, answer)
		}
	}
}

// releasedSent is what takes the requests of a database's own actions
// in a test: it lets every address through, keeps what was sent and
// answers that it came.
type releasedSent struct {
	mu   sync.Mutex
	took []string
}

func (r *releasedSent) Check(string, string) error { return nil }

func (r *releasedSent) Send(_ context.Context, req *OutboundRequest) (*OutboundReply, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.took = append(r.took, req.Method+" "+req.URL+" "+string(req.Body))
	return &OutboundReply{Status: 200, Body: []byte(`{}`)}, nil
}

func (r *releasedSent) all() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.took...)
}

// releasedOn are the releases whose databases the test opens, and the
// layout each wrote (engineSchema at its tag). A database in a file is
// brought to this engine's layout from that of v0.7.0 on
// (oldestUpgraded); a database on Postgres began with v0.10.0. A
// release adds its name here with its database (scripts/released.sh).
var releasedOn = map[string][]string{
	"file":     {"v0.10.0", "v0.11.0", "v0.7.0", "v0.8.0", "v0.9.0"},
	"postgres": {"v0.10.0", "v0.11.0"},
}

var releasedLayout = map[string]int{"v0.7.0": 13, "v0.8.0": 16, "v0.9.0": 16, "v0.10.0": 17, "v0.11.0": 17}

// released is what a released program answered about its database.
type released struct {
	Release string `json:"release"`
	Commit  string `json:"commit"`
	Made    string `json:"made"`
	On      string `json:"on"`
	Schema  int    `json:"schema"`
	// At is the moment the questions were asked, in seconds since 1970:
	// the clock of the database stands there while they are asked again,
	// so that what waits for its time still waits.
	At int64 `json:"at"`
	// Check is what the program's own check of the database said, with
	// nobody serving it: kept to be read. The test makes its own check.
	Check string `json:"check"`
	Asked []struct {
		As      string          `json:"as"`
		Command string          `json:"command"`
		Object  json.RawMessage `json:"object"`
		// First marks a question about a log that the other questions
		// write to: it is asked first.
		First   bool            `json:"first"`
		Answer  json.RawMessage `json:"answer"`
		Refused string          `json:"refused"`
	} `json:"asked"`
}

func releasedAnswers(t *testing.T, name string) *released {
	t.Helper()
	said := &released{}
	if err := json.Unmarshal(releasedUnpacked(t, name), said); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if said.Schema != releasedLayout[said.Release] {
		t.Fatalf("%s: the database of %s is of the layout %d, and that release wrote %d", name, said.Release, said.Schema, releasedLayout[said.Release])
	}
	return said
}

func (said *released) opens(t *testing.T, stem string) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "released.fado")
	if said.On == "postgres" {
		releasedOnPostgres(t, stem+".sql.gz", path)
	} else {
		releasedFile(t, stem+".fado.gz", path)
	}
	was := releasedRowsOf(t, path)
	if layout := was.one(t, "schema_version", "version"); layout != "i"+strconv.Itoa(said.Schema) {
		t.Fatalf("the database says its layout is %s, and %s wrote %d", layout, said.Release, said.Schema)
	}

	// The clock stands where the questions were asked, and no worker
	// runs: what the database holds changes only by what the test does.
	at := time.Unix(said.At, 0)
	o := Options{Users: true, Inbound: true, Outbox: OutboxOptions{Manual: true}, Now: func() time.Time { return at },
		Outbound: releasedOutbound{}, Secrets: releasedSecret}
	s, err := Open(path, o)
	if err != nil {
		t.Fatalf("the database of %s does not open: %v", said.Release, err)
	}
	check, err := s.checkLog(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	// Every row it had, with every value it had.
	is := releasedRowsOf(t, path)
	layout := releasedLayoutMark(t, path)
	for _, lost := range was.lostIn(is) {
		t.Error(lost)
	}
	if t.Failed() {
		t.FailNow()
	}

	// The log and its seals. A database written before the seal
	// (ADR-0103, layout 17) has none, and is sealed from the first event
	// this engine writes; one written with it has every event sealed,
	// and each seal is the bytes it was, which the rows above held.
	events, sealed := was.count("events", ""), was.count("events", "seal")
	if said.Schema < 17 {
		sealed = 0
	} else if sealed != events {
		t.Fatalf("%s sealed %d of its %d events", said.Release, sealed, events)
	}
	if len(check.Faults) > 0 {
		t.Fatalf("the check of the log finds %d faults, the first: %+v", len(check.Faults), check.Faults[0])
	}
	if check.Events != events || check.Sealed != sealed {
		t.Fatalf("the check counts %d events, %d of them sealed; the database had %d and %d", check.Events, check.Sealed, events, sealed)
	}
	if (check.SealedFrom != 0) != (sealed > 0) {
		t.Fatalf("the check says the log is sealed from %d, with %d sealed events", check.SealedFrom, sealed)
	}

	// Opened again, nothing changes: not a row, and not the layout.
	s, err = Open(path, o)
	if err != nil {
		t.Fatalf("the database does not open a second time: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if again := releasedRowsOf(t, path); !reflect.DeepEqual(is, again) {
		t.Fatalf("opening the database a second time changed it: %s", is.differs(again))
	}
	if again := releasedLayoutMark(t, path); again != layout {
		t.Fatalf("opening the database a second time wrote to its layout: the mark was %d and is %d", layout, again)
	}

	// Every question, asked again.
	s, err = Open(path, o)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if s != nil {
			s.Close()
		}
	}()
	said.asksAgain(t, s)
	if t.Failed() {
		t.FailNow()
	}

	// New work: an invoice written and sent on, a rate, and the queue
	// run, by the people of the story. The log checks again, and what
	// this engine wrote is sealed.
	ann, _ := s.releasedCaller("ann")
	ben, _ := s.releasedCaller("ben")
	olga, _ := s.releasedCaller("olga")
	for _, step := range []struct {
		as      Principal
		command string
		object  string
	}{
		{ann, "create", `{"class": "Invoice", "id": "INV-900", "values": {"customer": "jade", "issued": "2026-11-13", "net": "64.00 EUR", "lines": [{"sku": "TILE-30", "qty": 3, "price": "20.00 EUR"}]}}`},
		{ann, "set", `{"class": "Invoice", "id": "INV-002", "values": {"note": "The order on paper came."}}`},
		{ann, "transition", `{"class": "Invoice", "id": "INV-900", "transition": "submit"}`},
		{ben, "transition", `{"class": "Invoice", "id": "INV-008", "transition": "approve"}`},
		{ben, "import_rows", `{"table": "Rates", "rows": [{"currency": "CHF", "day": "2026-11-13", "rate": "4.5900", "source": "NBP"}]}`},
		{ben, "transition", `{"class": "Request", "id": "Q-001", "transition": "answer"}`},
		{olga, "drain", `{}`},
	} {
		if _, err := execCommand(ctx, s, step.as, step.command, []byte(step.object)); err != nil {
			t.Fatalf("new work on the database of %s: %s %s: %v", said.Release, step.command, step.object, err)
		}
	}
	posted, err := execCommand(ctx, s, ann, "table_rows", []byte(`{"table": "Posted"}`))
	if err != nil || !bytes.Contains(posted, []byte(`"INV-008"`)) {
		t.Fatalf("the rule of the invoice wrote no row of Posted: %v %s", err, posted)
	}
	check, err = s.checkLog(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(check.Faults) > 0 {
		t.Fatalf("after new work the check of the log finds %d faults, the first: %+v", len(check.Faults), check.Faults[0])
	}
	if check.Events <= events || check.Sealed != sealed+check.Events-events || check.SealedFrom == 0 {
		t.Fatalf("after new work the check counts %d events, %d sealed, from %d; before it were %d and %d", check.Events, check.Sealed, check.SealedFrom, events, sealed)
	}
	err = s.Close()
	s = nil
	if err != nil {
		t.Fatal(err)
	}
}

// asksAgain asks this engine every question the released program
// answered, as the same caller, and holds each answer to the one the
// program gave: the questions about a log that the others write to
// first, then the rest in their order.
func (said *released) asksAgain(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	if execCommand == nil {
		t.Fatal("the tests of the store were not given the command set")
	}
	for _, first := range []bool{true, false} {
		for i, q := range said.Asked {
			if q.First != first {
				continue
			}
			who, ok := s.releasedCaller(q.As)
			if !ok {
				t.Fatalf("question %d is asked as %s, whom the database does not have", i, q.As)
			}
			what := fmt.Sprintf("%s, asked by %s: %s", q.Command, q.As, q.Object)
			answer, err := execCommand(ctx, s, who, q.Command, q.Object)
			if q.Refused != "" {
				var refusal *Error
				if !errors.As(err, &refusal) || refusal.Code != q.Refused {
					t.Errorf("%s\n  %s refused it with %s; now: %v %s", what, said.Release, q.Refused, err, answer)
				}
				continue
			}
			if err != nil {
				t.Errorf("%s\n  %s answered it; now it is refused: %v", what, said.Release, err)
				continue
			}
			var then, now any
			if err := releasedJSON(q.Answer, &then); err != nil {
				t.Fatalf("%s: what %s answered: %v", what, said.Release, err)
			}
			if err := releasedJSON(answer, &now); err != nil {
				t.Fatalf("%s: the answer: %v", what, err)
			}
			if q.Command == "sql" {
				then, now = releasedByColumn(t, then), releasedByColumn(t, now)
			}
			for _, d := range releasedLess(q.Command, "", then, now) {
				t.Errorf("%s\n  %s", what, d)
			}
		}
	}
}

// caller is a user of the database as a server would name it from its
// key: its id, its kind and its groups.
func (s *Store) releasedCaller(id string) (Principal, bool) {
	s.people.mu.RLock()
	defer s.people.mu.RUnlock()
	u := s.people.users[id]
	if u == nil {
		return Principal{}, false
	}
	return Principal{ID: u.ID, Kind: u.Kind, Groups: u.Groups, System: u.System, Outside: u.Outside}, true
}

// The server of the story (scripts/released.sh) was started with the
// secrets of two connections, and its actions might call one host,
// which is not the host the connection's address names: so the action
// of the story that calls out is refused before anything is sent. The
// test opens the database the same way, and sends nothing either.
var releasedSecrets = map[string]string{
	"webhook/url":         "https://elsewhere.acme.example/in",
	"webhook/signing_key": "the-signing-key-of-the-story",
	"bank/signing_key":    "the-key-the-bank-signs-with",
}

func releasedSecret(_ context.Context, connection, name string) (string, error) {
	value, ok := releasedSecrets[connection+"/"+name]
	if !ok {
		return "", fmt.Errorf("the story has no secret %s of %s", name, connection)
	}
	return value, nil
}

type releasedOutbound struct{}

func (releasedOutbound) Check(connection, address string) error {
	if connection != "" && connection != "webhook" {
		return &Error{Code: CodeUnknownConnection, Message: "the story has no connection " + connection}
	}
	if address == "" {
		return nil
	}
	u, err := url.Parse(address)
	if err != nil || connection == "" || u.Hostname() != "hooks.acme.example" {
		return &Error{Code: CodeHostNotAllowed, Message: "the host is not one of the connection webhook"}
	}
	return nil
}

func (o releasedOutbound) Send(_ context.Context, req *OutboundRequest) (*OutboundReply, error) {
	if err := o.Check(req.Connection, req.URL); err != nil {
		return nil, err
	}
	return nil, errors.New("the test sends nothing")
}

// releasedLayoutMark is the mark of the layout of the database at a
// path (layoutMark), read behind the engine.
func releasedLayoutMark(t *testing.T, path string) int64 {
	t.Helper()
	db := behind(t, path)
	defer db.Close()
	return layoutMark(t, db)
}

// releasedFile writes the database of a release, kept packed, to a
// path of the test: the file in the repository is never opened.
func releasedFile(t *testing.T, packed, path string) {
	t.Helper()
	if err := os.WriteFile(path, releasedUnpacked(t, packed), 0o600); err != nil {
		t.Fatal(err)
	}
}

func releasedUnpacked(t *testing.T, packed string) []byte {
	t.Helper()
	f, err := os.Open(packed)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("%s: %v", packed, err)
	}
	all, err := io.ReadAll(z)
	if err != nil {
		t.Fatalf("%s: %v", packed, err)
	}
	return all
}

// releasedSchema is the schema the released program wrote its database
// to (scripts/released.sh), by which pg_dump names everything in it.
const releasedSchema = "released"

// releasedOnPostgres makes the database of a release, kept as pg_dump
// wrote it, in the schema the path of the test stands for. It is sent
// by pgx's own driver, in one trip and as it is: the store's driver
// spells each statement for Postgres, and this text is Postgres's own.
func releasedOnPostgres(t *testing.T, packed, path string) {
	t.Helper()
	u, err := url.Parse(testPath(path))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	schema := q.Get("schema")
	q.Del("schema")
	u.RawQuery = q.Encode()
	// A line that begins with a backslash is for psql alone.
	var lines []string
	for _, line := range strings.Split(string(releasedUnpacked(t, packed)), "\n") {
		if !strings.HasPrefix(line, `\`) {
			lines = append(lines, line)
		}
	}
	text := strings.Join(lines, "\n")
	// pg_dump names everything by the schema it was in. The name is put
	// where it stands before a dot; the story has no text that holds it.
	text = strings.ReplaceAll(text, "CREATE SCHEMA "+releasedSchema+";", `CREATE SCHEMA "`+schema+`";`)
	text = strings.ReplaceAll(text, releasedSchema+".", `"`+schema+`".`)
	db, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// One connection, closed after: pg_dump empties the search path of
	// the session it writes for.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(0)
	if _, err := db.Exec(text); err != nil {
		t.Fatalf("the database %s is not taken by Postgres: %v", packed, err)
	}
}

// rows are the rows of every table of a database, read behind the
// engine: by table, each row a value for each column.
type releasedRows map[string][]map[string]string

// everyRow reads every row of every table of the database at a path,
// as a tool of the database would: each value with its kind, a text,
// a number or bytes, so that one is not taken for another.
func releasedRowsOf(t *testing.T, path string) releasedRows {
	t.Helper()
	db := behind(t, path)
	defer db.Close()
	list := "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'"
	if testPath != nil {
		list = "SELECT table_name::text FROM information_schema.tables WHERE table_schema = current_schema() AND table_type = 'BASE TABLE'"
	}
	var tables []string
	found, err := db.Query(list)
	if err != nil {
		t.Fatal(err)
	}
	for found.Next() {
		var name string
		if err := found.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	if err := errors.Join(found.Err(), found.Close()); err != nil {
		t.Fatal(err)
	}
	all := releasedRows{}
	for _, table := range tables {
		all[table] = []map[string]string{}
		found, err := db.Query("SELECT * FROM " + quote(table))
		if err != nil {
			t.Fatalf("read %s: %v", table, err)
		}
		columns, err := found.Columns()
		if err != nil {
			t.Fatal(err)
		}
		for found.Next() {
			values := make([]any, len(columns))
			into := make([]any, len(columns))
			for i := range values {
				into[i] = &values[i]
			}
			if err := found.Scan(into...); err != nil {
				t.Fatalf("read %s: %v", table, err)
			}
			row := map[string]string{}
			for i, column := range columns {
				row[column] = releasedValue(values[i])
			}
			all[table] = append(all[table], row)
		}
		if err := errors.Join(found.Err(), found.Close()); err != nil {
			t.Fatalf("read %s: %v", table, err)
		}
	}
	return all
}

func releasedValue(v any) string {
	switch v := v.(type) {
	case nil:
		return "null"
	case []byte:
		return "x" + hex.EncodeToString(v)
	case string:
		return "s" + v
	case int64:
		return "i" + strconv.FormatInt(v, 10)
	case float64:
		return "f" + strconv.FormatFloat(v, 'g', -1, 64)
	case bool:
		return "b" + strconv.FormatBool(v)
	case time.Time:
		return "t" + v.UTC().Format(time.RFC3339Nano)
	}
	return fmt.Sprintf("%T %v", v, v)
}

// one is the value of a table that has one row.
func (r releasedRows) one(t *testing.T, table, column string) string {
	t.Helper()
	if len(r[table]) != 1 {
		t.Fatalf("the table %s has %d rows", table, len(r[table]))
	}
	return r[table][0][column]
}

// count is how many rows a table has, or how many hold a value in a
// column.
func (r releasedRows) count(table, column string) int {
	n := 0
	for _, row := range r[table] {
		if column == "" || (row[column] != "null" && row[column] != "") {
			n++
		}
	}
	return n
}

// lostIn says every row the database had that it no longer has as it
// was: a table that is gone, a column that is gone, a row with another
// value in a column it had. A column or a row the engine added is not
// one. The rows are matched as wholes: a table has no key that every
// layout shares.
//
// What bringing a database to this engine changes on purpose is named
// in releasedChanged, each with what decided it.
func (was releasedRows) lostIn(is releasedRows) []string {
	var lost []string
	var tables []string
	for table := range was {
		tables = append(tables, table)
	}
	sort.Strings(tables)
	for _, table := range tables {
		now, ok := is[table]
		if !ok {
			lost = append(lost, "the table "+table+" is gone")
			continue
		}
		var columns []string
		if len(was[table]) > 0 {
			for column := range was[table][0] {
				columns = append(columns, column)
			}
			sort.Strings(columns)
		}
		whole := func(row map[string]string) string {
			var b strings.Builder
			for _, column := range columns {
				v, ok := row[column]
				if !ok {
					v = "(no column)"
				}
				b.WriteString(column + "=" + v + "\x00")
			}
			return b.String()
		}
		have := map[string]int{}
		for _, row := range now {
			have[whole(row)]++
		}
		for _, row := range was[table] {
			w := whole(row)
			if have[w] == 0 && releasedMayChange(table, row) {
				continue
			}
			if have[w] == 0 {
				lost = append(lost, fmt.Sprintf("a row of %s is gone or changed: %s", table, strings.ReplaceAll(w, "\x00", " ")))
				continue
			}
			have[w]--
		}
	}
	return lost
}

// releasedChanged are the rows that bringing a database to this engine
// changes on purpose, each with what decided it.
var releasedChanged = []struct {
	table string
	row   func(row map[string]string) bool
	why   string
}{
	{"schema_version", func(map[string]string) bool { return true },
		"the number of the layout, which the step to this engine's layout writes (upgradeSchema)"},
	{"fado_objects", func(map[string]string) bool { return true },
		"on Postgres, the engine's own list of the tables and the views of the schema, each with the statement that made it, as SQLite keeps one of a file (ADR-0104, item 21): a step of the layout writes the statement of what it changes, here the events and their views (ADR-0148)"},
	{"metadata", func(row map[string]string) bool { return row["key"] == "s"+layoutKey },
		"on Postgres, the mark of the statements that make the engine's own tables, which changes with them (ADR-0104)"},
	{"classes", func(row map[string]string) bool { return row["name"] == "s"+model.SubstitutionClass },
		"the class the engine brings to every database is defined again in this engine's words, as its next version; the definition it had stays a version of the class, in class_versions, which is held as every other table (ADR-0039, ADR-0053)"},
}

func releasedMayChange(table string, row map[string]string) bool {
	for _, changed := range releasedChanged {
		if changed.table == table && changed.row(row) {
			return true
		}
	}
	return false
}

// differs says the first difference between the rows of two readings.
func (r releasedRows) differs(other releasedRows) string {
	for table, now := range other {
		if !reflect.DeepEqual(r[table], now) {
			return fmt.Sprintf("the table %s had %d rows and has %d, or another value in one", table, len(r[table]), len(now))
		}
	}
	for table := range r {
		if _, ok := other[table]; !ok {
			return "the table " + table + " is gone"
		}
	}
	return "nothing found"
}

// unmarshalExact reads JSON with every number as it is written.
func releasedJSON(text []byte, into *any) error {
	d := json.NewDecoder(bytes.NewReader(text))
	d.UseNumber()
	return d.Decode(into)
}

// byColumn turns the answer of the sql command, the names of the
// columns and each row as a list, into rows by column: a view may gain
// a column, as an object gains a member.
func releasedByColumn(t *testing.T, answer any) any {
	t.Helper()
	m, _ := answer.(map[string]any)
	columns, _ := m["columns"].([]any)
	list, _ := m["rows"].([]any)
	if columns == nil {
		t.Fatalf("an answer of sql without columns: %v", answer)
	}
	out := make([]any, 0, len(list))
	for _, r := range list {
		values, _ := r.([]any)
		row := map[string]any{}
		for i, column := range columns {
			if i < len(values) {
				row[column.(string)] = values[i]
			}
		}
		out = append(out, row)
	}
	return map[string]any{"rows": out}
}

// answersLess says where an answer of this engine says less than, or
// otherwise than, the answer a released program gave: a member that is
// gone, another value, a list of another length. A member this engine
// adds is let through.
func releasedLess(command, at string, then, now any) []string {
	if allowed, ok := releasedAnswersChanged[command+" "+at]; ok && allowed.holds != nil && allowed.holds(then, now) {
		return nil
	}
	switch then := then.(type) {
	case map[string]any:
		nowMap, ok := now.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s was an object and is %s", at, releasedShown(now))}
		}
		var names []string
		for name := range then {
			names = append(names, name)
		}
		sort.Strings(names)
		var out []string
		for _, name := range names {
			value, ok := nowMap[name]
			if !ok {
				if allowed, dropped := releasedAnswersChanged[command+" "+at+"/"+name]; dropped && allowed.holds == nil {
					continue
				}
				out = append(out, fmt.Sprintf("%s/%s is gone; it was %s", at, name, releasedShown(then[name])))
				continue
			}
			out = append(out, releasedLess(command, at+"/"+name, then[name], value)...)
		}
		return out
	case []any:
		nowList, ok := now.([]any)
		if !ok {
			return []string{fmt.Sprintf("%s was a list and is %s", at, releasedShown(now))}
		}
		if len(nowList) != len(then) {
			return []string{fmt.Sprintf("%s had %d entries and has %d: was %s, is %s", at, len(then), len(nowList), releasedShown(then), releasedShown(now))}
		}
		var out []string
		for i := range then {
			out = append(out, releasedLess(command, at+"/*", then[i], nowList[i])...)
		}
		return out
	}
	if !reflect.DeepEqual(then, now) {
		return []string{fmt.Sprintf("%s was %s and is %s", at, releasedShown(then), releasedShown(now))}
	}
	return nil
}

func releasedShown(v any) string {
	text, _ := json.Marshal(v)
	if len(text) > 300 {
		return string(text[:300]) + "…"
	}
	return string(text)
}

// releasedAnswersChanged names, by the command and the place in its
// answer (a member of a list is "*"), each thing this engine answers
// otherwise than a released program did, on purpose, with the record
// that decided it. holds says whether a difference is the one meant;
// a place with no holds is a member that may be gone.
var releasedAnswersChanged map[string]releasedChange

func init() {
	releasedAnswersChanged = releasedChanges()
}

func releasedChanges() map[string]releasedChange {
	return map[string]releasedChange{
		"list_apps /apps": {why: "the app System, which every database has (ADR-0092)",
			holds: releasedGains("list_apps", "/apps", "System")},
		"list_classes /classes": {why: "the class of design records, which the engine brings (ADR-0114)",
			holds: releasedGains("list_classes", "/classes", "DesignRecord")},
		"list_schemas /schemas": {why: "the schema Image, the tenth the engine brings (ADR-0113)",
			holds: releasedGains("list_schemas", "/schemas", "Image")},
		"list_tables /tables": {why: "the system tables, which show what the database holds as rows (ADR-0092, ADR-0135)",
			holds: releasedGains("list_tables", "/tables", "SystemApps", "SystemClasses", "SystemUsers", "SystemGroups", "SystemDocuments")},
		"list_actions /actions": {why: "the six actions that tell people, which the server carries out (ADR-0118)",
			holds: releasedGains("list_actions", "/actions", "notify.push", "notify.mail", "notify.sms", "notify.slack", "notify.teams", "notify.chat")},
		"list_actions /actions/*": {why: "whether this process carries out an action that tells people: the server of the story did, and a database opened by a test has nobody to tell (ADR-0118, item 5)",
			holds: func(then, now any) bool {
				was, _ := then.(map[string]any)
				is, _ := now.(map[string]any)
				name, _ := was["name"].(string)
				if !strings.HasPrefix(name, model.TellNamespace+".") || was["available"] != true || is["available"] != false {
					return false
				}
				rest := map[string]any{}
				for member, value := range was {
					if member != "available" {
						rest[member] = value
					}
				}
				return len(releasedLess("list_actions", "/actions/*", rest, is)) == 0
			}},
		"log /entries/*/what": {why: "the commands that went with passwords are gone, and the one log shows what was done with them by the word its entry was written in (ADR-0088, item 11, step 4; changeCommands)",
			holds: func(then, now any) bool {
				return (then == "create_password_link" && now == "password_link_made") || (then == "clear_second_step" && now == "second_step_cleared")
			}},
		"get_class /class/notes": {why: "a class that has a state named start is told that the word is also the place a document is before it is made (ADR-0131, item 1)",
			holds: func(then, now any) bool {
				was, _ := then.([]any)
				is, _ := now.([]any)
				var rest []any
				for _, note := range is {
					m, _ := note.(map[string]any)
					path, _ := m["path"].(string)
					if m["code"] == "reserved_name" && strings.HasPrefix(path, "/states/list/") {
						continue
					}
					rest = append(rest, note)
				}
				return len(rest) == len(was) && len(rest) < len(is) && len(releasedLess("get_class", "/class/notes/-", was, rest)) == 0
			}},
		"list_actions /actions/*/params": {why: "the action create says which making it takes (ADR-0131)",
			holds: releasedGains("list_actions", "/actions/*/params", "transition")},
	}
}

// releasedGains holds when a list of a command is the list it was with
// the named entries, the engine's own, among them: every entry it had is
// there, in its order and as it was, and nothing else is new.
func releasedGains(command, at string, names ...string) func(then, now any) bool {
	return func(then, now any) bool {
		was, _ := then.([]any)
		is, _ := now.([]any)
		name := func(entry any) string {
			if m, ok := entry.(map[string]any); ok {
				entry = m["name"]
			}
			text, _ := entry.(string)
			return text
		}
		had := map[string]bool{}
		for _, entry := range was {
			had[name(entry)] = true
		}
		var rest []any
		for _, entry := range is {
			gained := false
			for _, n := range names {
				gained = gained || (name(entry) == n && !had[n])
			}
			if !gained {
				rest = append(rest, entry)
			}
		}
		if len(rest) != len(was) {
			return false
		}
		for i := range was {
			if len(releasedLess(command, at+"/*", was[i], rest[i])) > 0 {
				return false
			}
		}
		return true
	}
}

type releasedChange struct {
	why   string
	holds func(then, now any) bool
}
