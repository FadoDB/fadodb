package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/MojoHand70/fadodb/fado"
	"github.com/MojoHand70/fadodb/internal/model"
	"github.com/MojoHand70/fadodb/internal/store"
)

const sandboxUsage = `fadodb sandbox new - make a sandbox of a database, on the machine that holds it

Usage:
  fadodb sandbox new FILE --of DATABASE --admin ID [--with-documents --reason TEXT]

Makes a new database at FILE, which must not exist, as a sandbox of
DATABASE: a second database where a change to its apps is tried, with
test documents nobody at DATABASE sees, before it goes to DATABASE by
an import. Either may be the address of a database on Postgres.

  --of DATABASE    the database the sandbox is made of; it is read, and
                   nothing in it changes
  --admin ID       the person the sandbox is for: made an administrator
                   and a designer of it, with a key printed once
  --with-documents the documents of DATABASE too, the rows of its tables
                   and their files, as fadodb app export --data carries
                   them: an administrator's choice, which needs the reason
                   why, and the log of reads of DATABASE keeps it
  --reason TEXT    why the sandbox holds the documents of DATABASE

The sandbox gets every app of DATABASE as fadodb app export and fadodb
app import carry it, without documents: its tables and classes and the
action definitions their rules name. It gets every group of DATABASE by
name and description, with nobody in it, and the text limit, the
largest file and the time zone of DATABASE. No document, row of a table
or file is copied unless --with-documents says so, and no user, key,
member or secret ever is.

The sandbox knows it is one, for good: whoami answers
"sandbox": {"of": NAME}, NAME being the file name of DATABASE without
its extension, and fadodb serve says it. See docs/manual/apps.md and
ADR-0110.
`

// runSandbox is "fadodb sandbox new FILE --of DATABASE --admin ID"
// (ADR-0110): a second database, with the apps of the first carried by
// their packages (ADR-0108), its groups by name and one person to work
// in it.
func runSandbox(args []string, stdout, stderr io.Writer) int {
	const name = "fadodb sandbox new"
	if len(args) == 0 || args[0] != "new" {
		fmt.Fprint(stderr, sandboxUsage)
		if len(args) == 1 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
			return 0
		}
		return 2
	}
	fs := flags(name)
	of := fs.String("of", "", "")
	admin := fs.String("admin", "", "")
	documents := fs.Bool("with-documents", false, "")
	reason := fs.String("reason", "", "")
	rest, err := parse(fs, args[1:])
	if err != nil {
		return asked(name, sandboxUsage, err, stderr)
	}
	switch {
	case len(rest) != 1:
		return asked(name, sandboxUsage, errors.New("give the file of the sandbox to make"), stderr)
	case *of == "":
		return asked(name, sandboxUsage, errors.New("say which database the sandbox is of, with --of DATABASE"), stderr)
	case *admin == "":
		return asked(name, sandboxUsage, errors.New("say who the sandbox is for, with --admin ID"), stderr)
	case *reason != "" && !*documents:
		return asked(name, sandboxUsage, errors.New("--reason is for a sandbox --with-documents"), stderr)
	}
	path := rest[0]
	// A sandbox is made where there is nothing, as a database is by init.
	there, err := store.Exists(path)
	if _, serr := os.Stat(path); err == nil && serr == nil {
		there = true
	}
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return 1
	}
	if there {
		fmt.Fprintf(stderr, "%s: %s exists; a sandbox is made where there is none\n", name, store.Shown(path))
		return 1
	}
	if code, stop := missing(name, *of, stderr); stop {
		return code
	}
	src, err := fado.Open(*of, fado.Options{Users: true, Alone: name, Outbox: leavesTheQueue})
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		if fado.ErrorCode(err) == "in_use" {
			fmt.Fprintf(stderr, "  a sandbox is made of a database no server holds: stop the server of %s for the moment it takes\n", store.Shown(*of))
		}
		return 1
	}
	defer src.Close()
	ctx := context.Background()

	// Everything is read and checked before anything is made: the
	// package of each app, in an order in which each finds what it needs.
	apps, left, err := packagesOf(ctx, src, *documents, *reason)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return 1
	}
	groups, err := src.Groups(ctx, onTheMachine)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return 1
	}
	called := sandboxName(*of)
	db, err := fado.Open(path, fado.Options{Users: true, Alone: name, Outbox: leavesTheQueue, SandboxOf: called,
		MaxText: src.MaxText(), MaxBlob: src.MaxBlob(), TimeZone: src.TimeZone(), MaxQuestion: src.MaxQuestion()})
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		unmade(path, stderr)
		return 1
	}
	key, made, err := fill(ctx, db, apps, groups, *admin, *documents)
	if cerr := db.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		unmade(path, stderr)
		return 1
	}
	// The key alone goes to standard output, so that a script takes it;
	// what is said about it goes beside.
	fmt.Fprintln(stdout, key.Secret)
	shown := store.Shown(path)
	if *documents {
		fmt.Fprintf(stderr, "made the sandbox %s of %s, with its documents; the log of reads of %s keeps why:\n", shown, called, called)
	} else {
		fmt.Fprintf(stderr, "made the sandbox %s of %s, without its documents:\n", shown, called)
	}
	for _, line := range made {
		fmt.Fprintln(stderr, "  "+line)
	}
	var names []string
	for _, g := range groups {
		names = append(names, g.Name)
	}
	if len(names) > 0 {
		fmt.Fprintf(stderr, "  the groups %s, with nobody in them\n", strings.Join(names, ", "))
	}
	for _, line := range left {
		fmt.Fprintln(stderr, "not in the sandbox: "+line)
	}
	fmt.Fprintf(stderr, "%s is an administrator and a designer of it, and the key above is the key %s of %s, shown this once\n", key.User, key.ID, key.User)
	fmt.Fprintf(stderr, "serve it on a port of its own:\n  %s serve %s --listen 127.0.0.1:8081\n", self(), shown)
	return 0
}

// sandboxPackage is the package of one app of the database a sandbox is
// made of, as fadodb app export writes it.
type sandboxPackage struct {
	app string
	raw []byte
	pkg *store.AppPackage
}

// packagesOf exports every app of the database, without data, in an
// order in which each app finds there what it needs of the others, and
// says what of the database no package carries. An app that needs a
// class or a table of no app, or apps that need each other's, are
// refused: the sandbox could not hold them as the database does.
func packagesOf(ctx context.Context, db *fado.DB, documents bool, reason string) ([]sandboxPackage, []string, error) {
	var all []sandboxPackage
	holds := map[string]string{} // a class's or a table's name, in upper case, and its app
	carried := map[string]bool{}
	for _, app := range db.Apps() {
		var buf bytes.Buffer
		as := []fado.Option{appOnTheMachine}
		if documents {
			// Without a reason the engine refuses, and says why.
			as = []fado.Option{readsOnTheMachine, fado.WithData(), fado.Reason(reason)}
		}
		if err := db.ExportApp(ctx, &buf, app, as...); err != nil {
			return nil, nil, fmt.Errorf("the app %s: %w", app, err)
		}
		pkg, err := store.ReadPackage(buf.Bytes())
		if err != nil {
			return nil, nil, fmt.Errorf("the app %s: %w", app, err)
		}
		for _, held := range []struct {
			kind string
			defs []json.RawMessage
		}{{"table", pkg.Definitions.Tables}, {"class", pkg.Definitions.Classes}, {"action", pkg.Definitions.Actions}} {
			for _, d := range held.defs {
				var head struct {
					Name string `json:"name"`
				}
				if err := json.Unmarshal(d, &head); err != nil {
					return nil, nil, fmt.Errorf("the app %s: %w", app, err)
				}
				carried[held.kind+" "+strings.ToUpper(head.Name)] = true
				if held.kind != "action" {
					holds[strings.ToUpper(head.Name)] = pkg.App
				}
			}
		}
		all = append(all, sandboxPackage{app: pkg.App, raw: buf.Bytes(), pkg: pkg})
	}
	// Each app after the apps whose things it needs.
	var ordered []sandboxPackage
	placed := map[string]bool{}
	for len(ordered) < len(all) {
		progress := false
		for _, p := range all {
			if placed[p.app] {
				continue
			}
			ready := true
			for _, n := range p.pkg.Needs {
				app, ok := holds[strings.ToUpper(n.Name)]
				if !ok {
					return nil, nil, fmt.Errorf("the app %s needs the %s %s, which belongs to no app, and a sandbox carries apps; give %s an app first", p.app, n.Kind, n.Name, n.Name)
				}
				if !placed[app] {
					ready = false
				}
			}
			if ready {
				ordered = append(ordered, p)
				placed[p.app] = true
				progress = true
			}
		}
		if !progress {
			var waiting []string
			for _, p := range all {
				if !placed[p.app] {
					waiting = append(waiting, p.app)
				}
			}
			return nil, nil, fmt.Errorf("the apps %s need each other's classes or tables, and an app is imported after what it needs; move what they share into one of them", strings.Join(waiting, ", "))
		}
	}
	// What no package carries.
	var left []string
	for _, n := range db.Classes() {
		// The engine brings Substitution to every database, a sandbox too.
		if !carried["class "+strings.ToUpper(n)] && !strings.EqualFold(n, model.SubstitutionClass) {
			left = append(left, "the class "+n+", which belongs to no app")
		}
	}
	for _, n := range db.Tables() {
		if !carried["table "+strings.ToUpper(n)] && !model.IsSystemTable(n) {
			left = append(left, "the table "+n+", which belongs to no app")
		}
	}
	for _, a := range db.Actions() {
		if a.Version > 0 && !carried["action "+strings.ToUpper(a.Name)] {
			left = append(left, "the action "+a.Name+", which no rule of an app calls")
		}
	}
	vocabulary := map[string]bool{}
	for _, n := range model.VocabularyNames() {
		vocabulary[n] = true
	}
	for _, n := range db.Schemas() {
		if !vocabulary[n] {
			left = append(left, "the schema "+n+": schemas do not travel yet")
		}
	}
	for _, i := range db.Inlets() {
		left = append(left, "the inlet "+i.Name+": inlets do not travel yet")
	}
	for _, w := range db.ListWords(fado.WordsOf{}) {
		left = append(left, "the words "+w.Name+": words do not travel yet")
	}
	return ordered, left, nil
}

// fill brings the packages and the groups into the new sandbox, makes
// the person it is for and their key, and says, an app a line, what it
// brought.
func fill(ctx context.Context, db *fado.DB, apps []sandboxPackage, groups []*fado.Group, admin string, documents bool) (*fado.UserKey, []string, error) {
	for _, g := range groups {
		if _, err := db.CreateGroup(ctx, fado.Group{Name: g.Name, Label: g.Label, Description: g.Description}, onTheMachine); err != nil {
			return nil, nil, fmt.Errorf("the group %s: %w", g.Name, err)
		}
	}
	var made []string
	for _, p := range apps {
		as := []fado.Option{appOnTheMachine}
		if documents {
			as = append(as, fado.WithData())
		}
		plan, err := db.ImportApp(ctx, p.raw, as...)
		if err != nil {
			return nil, nil, fmt.Errorf("the app %s: %w", p.app, err)
		}
		var things []string
		for _, t := range plan.Things {
			switch {
			case t.Kind == "app" || t.Status == fado.ImportThere:
			case t.Kind == fado.ImportDocuments:
				things = append(things, strconv.Itoa(t.Count)+" documents of "+t.Name)
			case t.Kind == fado.ImportRows:
				things = append(things, strconv.Itoa(t.Count)+" rows of "+t.Name)
			case t.Kind == fado.ImportFiles && t.Count == 1:
				things = append(things, "1 file")
			case t.Kind == fado.ImportFiles:
				things = append(things, strconv.Itoa(t.Count)+" files")
			case t.Status == fado.ImportNew || t.Status == fado.ImportUnchanged:
				things = append(things, t.Kind+" "+t.Name)
			default:
				// A sandbox holds each thing as the database does: a copy
				// or a new version would make it another.
				return nil, nil, fmt.Errorf("the app %s: the %s %s came in as %s, and a sandbox holds it as its database does", p.app, t.Kind, t.Name, t.Status)
			}
		}
		if len(things) == 0 {
			if p.app == "System" {
				continue
			}
			things = append(things, "nothing in it yet")
		}
		made = append(made, "app "+p.app+": "+strings.Join(things, ", "))
	}
	if _, err := db.CreateUser(ctx, fado.User{ID: admin, Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators, fado.GroupDesigners}}, onTheMachine); err != nil {
		return nil, nil, err
	}
	key, err := db.CreateKey(ctx, admin, "sandbox", "", onTheMachine)
	if err != nil {
		return nil, nil, err
	}
	return key, made, nil
}

// sandboxName is the name a sandbox is of: the file name of the
// database without its extension, as acme for /srv/acme.fado; on
// Postgres, the schema the address names, or else its database.
func sandboxName(path string) string {
	if store.OnPostgres(path) {
		if u, err := url.Parse(path); err == nil {
			if s := u.Query().Get("schema"); s != "" {
				return s
			}
			if d := strings.TrimPrefix(u.Path, "/"); d != "" {
				return d
			}
		}
		return "postgres"
	}
	base := filepath.Base(path)
	if n := strings.TrimSuffix(base, filepath.Ext(base)); n != "" {
		return n
	}
	return base
}

// unmade takes away what a sandbox that could not be made left behind:
// on the machine, the files of a database that was not there before; on
// Postgres the command says what is left, since it drops nothing there.
func unmade(path string, stderr io.Writer) {
	if store.OnPostgres(path) {
		fmt.Fprintf(stderr, "  the sandbox at %s is made in part: drop its schema before you make it again\n", store.Shown(path))
		return
	}
	for _, f := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(stderr, "  %v\n", err)
		}
	}
}
