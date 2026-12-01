package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/MojoHand70/fadodb/fado"
)

const appUsage = `fadodb app - take an app out of one database and into another, on the machine

Usage:
  fadodb app export APP FILE --db DATABASE
                     write the package of an app, without its documents, to FILE
  fadodb app import FILE --db DATABASE [--yes]
                     say what an import of the package would do, thing by thing,
                     and with --yes do it: all of it, or nothing when anything
                     is refused

A package holds the app, its tables and classes, the action definitions
their rules name and the groups their formulas name, by name and
description: never users, members, keys or secrets. A thing of the app
that the database has gets a new version, and no document is touched; a
name another app holds becomes a numbered copy, Destination_2, and the
package's references follow it. See docs/manual/apps.md and ADR-0108.
`

// appOnTheMachine is who an export and an import on the machine are done
// as: whoever holds the database file designs its apps.
var appOnTheMachine = fado.As(fado.Principal{System: []string{fado.GroupAdministrators, fado.GroupDesigners}})

// runApp is "fadodb app export …" and "fadodb app import …" (ADR-0108).
func runApp(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || (args[0] != "export" && args[0] != "import") {
		fmt.Fprint(stderr, appUsage)
		if len(args) == 1 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
			return 0
		}
		return 2
	}
	name := "fadodb app " + args[0]
	fs := flags(name)
	path := fs.String("db", "", "")
	yes := fs.Bool("yes", false, "")
	rest, err := parse(fs, args[1:])
	if err != nil {
		return asked(name, appUsage, err, stderr)
	}
	ctx := context.Background()
	if args[0] == "export" {
		if *yes {
			return asked(name, appUsage, errors.New("--yes is for an import"), stderr)
		}
		if len(rest) != 2 {
			return asked(name, appUsage, errors.New("give the name of the app and the file to write"), stderr)
		}
		db, code := openOnTheMachine(name, *path, stderr)
		if db == nil {
			return code
		}
		defer db.Close()
		f, err := os.OpenFile(rest[1], os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			fmt.Fprintf(stderr, "%s: %v; a package is never written over a file\n", name, err)
			return 1
		}
		if err := db.ExportApp(ctx, f, rest[0], appOnTheMachine); err != nil {
			f.Close()
			os.Remove(rest[1])
			fmt.Fprintf(stderr, "%s: %v\n", name, err)
			return 1
		}
		if err := f.Close(); err != nil {
			os.Remove(rest[1])
			fmt.Fprintf(stderr, "%s: %v\n", name, err)
			return 1
		}
		fmt.Fprintf(stderr, "wrote the package of %s, without its documents, to %s\n", rest[0], rest[1])
		return 0
	}
	if len(rest) != 1 {
		return asked(name, appUsage, errors.New("give the file of the package"), stderr)
	}
	pkg, err := os.ReadFile(rest[0])
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return 1
	}
	db, code := openOnTheMachine(name, *path, stderr)
	if db == nil {
		return code
	}
	defer db.Close()
	plan, err := db.PreviewImport(ctx, pkg, appOnTheMachine)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return 1
	}
	writePlan(stdout, plan)
	if plan.Refused {
		fmt.Fprintf(stderr, "%s: the import is refused, and nothing was written\n", name)
		return 1
	}
	if !*yes {
		fmt.Fprintf(stderr, "nothing was imported: give --yes to import %s as above\n", plan.App)
		return 0
	}
	if _, err := db.ImportApp(ctx, pkg, appOnTheMachine); err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return 1
	}
	fmt.Fprintf(stderr, "imported %s\n", plan.App)
	return 0
}

// writePlan writes what an import does, a line for each thing.
func writePlan(w io.Writer, plan *fado.ImportPreview) {
	for _, t := range plan.Things {
		line := t.Kind + " " + t.Name + ": "
		switch t.Status {
		case fado.ImportNew:
			line += "new"
		case fado.ImportUnchanged:
			line += "unchanged"
		case fado.ImportVersion:
			line += "version " + strconv.Itoa(t.Version)
			if t.Replaces != nil {
				line += ", in place of version " + strconv.Itoa(t.Replaces.Version)
				if t.Replaces.By != "" {
					line += " by " + t.Replaces.By
				}
			}
		case fado.ImportCopy:
			line += "a numbered copy, " + t.As + ": the name is another app's here"
		case fado.ImportThere:
			line += "of another app, there"
		case fado.ImportRefused:
			line += "refused"
			for _, d := range t.Refusals {
				line += "\n  " + d.Code
				if d.Path != "" {
					line += " at " + d.Path
				}
				line += ": " + d.Message
			}
		}
		fmt.Fprintln(w, line)
	}
	for _, g := range plan.Groups {
		status := g.Status
		if status == fado.ImportThere {
			status = "there"
		}
		fmt.Fprintln(w, "group "+g.Name+": "+status)
	}
}
