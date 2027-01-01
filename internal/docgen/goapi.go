package docgen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// The Go packages a program imports, as the list of what 1.0 promises
// holds them (ADR-0150, item 9): every exported name with its form. The
// four packages are mostly other names for what the engine's own
// packages declare, so a name alone says little: the form of a type is
// its exported fields and methods, wherever they are declared, and a
// type of the engine's own that an exported form names is listed too,
// under its own package.
//
// The forms are worked out by the Go type checker, from the source of
// the four packages and from what the compiler wrote down of the
// packages they import, which `go list -export` says where to find. No
// package is needed for it that the standard library does not have.

// module is the path of the engine's Go module.
const module = "github.com/FadoDB/fadodb"

// listed is what `go list` says of a package.
type listed struct {
	ImportPath string
	Dir        string
	Export     string
	GoFiles    []string
	Error      *struct{ Err string }
}

// goAPI answers the lines of the Go packages named, each a directory of
// the repository.
func goAPI(repo string, packages []string) ([]string, error) {
	args := []string{"list", "-export", "-deps", "-json=ImportPath,Dir,Export,GoFiles,Error"}
	if raced {
		// The packages were compiled for the race detector to run this
		// test; asking for the same spares compiling them again.
		args = append(args, "-race")
	}
	for _, p := range packages {
		args = append(args, "./"+p)
	}
	cmd := exec.Command("go", args...)
	cmd.Dir = repo
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	said, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list could not say where the compiled packages are: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	exports, found := map[string]string{}, map[string]*listed{}
	dec := json.NewDecoder(bytes.NewReader(said))
	for dec.More() {
		p := &listed{}
		if err := dec.Decode(p); err != nil {
			return nil, err
		}
		if p.Error != nil {
			return nil, fmt.Errorf("go list: %s: %s", p.ImportPath, p.Error.Err)
		}
		exports[p.ImportPath] = p.Export
		found[p.ImportPath] = p
	}
	fset := token.NewFileSet()
	imp := importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
		file := exports[path]
		if file == "" {
			return nil, fmt.Errorf("go list named no compiled form of %s", path)
		}
		return os.Open(file)
	})
	w := &apiWriter{public: map[string]bool{}, seen: map[*types.TypeName]bool{}}
	var checked []*types.Package
	for _, p := range packages {
		path := module + "/" + p
		w.public[path] = true
		l := found[path]
		if l == nil {
			return nil, fmt.Errorf("go list did not name %s", path)
		}
		var files []*ast.File
		for _, name := range l.GoFiles {
			f, err := parser.ParseFile(fset, filepath.Join(l.Dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				return nil, err
			}
			files = append(files, f)
		}
		conf := types.Config{Importer: imp, IgnoreFuncBodies: true}
		pkg, err := conf.Check(path, fset, files, nil)
		if err != nil {
			return nil, fmt.Errorf("the type checker could not read %s: %w", p, err)
		}
		checked = append(checked, pkg)
	}
	for _, pkg := range checked {
		w.packageLines(pkg)
	}
	// The types of the engine's own that the forms above name, and the
	// ones those name, until no new one turns up.
	for len(w.queue) > 0 {
		tn := w.queue[0]
		w.queue = w.queue[1:]
		w.typeLines(tn.Pkg(), tn)
	}
	return w.lines, nil
}

// apiWriter writes the lines of the Go packages.
type apiWriter struct {
	lines []string
	// public are the packages a program imports, by their paths.
	public map[string]bool
	// seen are the types of the engine's own that are listed or wait to
	// be; queue the ones that wait.
	seen  map[*types.TypeName]bool
	queue []*types.TypeName
}

// where names a package in the key of a line: its directory in the
// repository.
func where(pkg *types.Package) string {
	return strings.TrimPrefix(pkg.Path(), module+"/")
}

// qualify names a package inside a form: its own name, as Go code
// writes it.
func qualify(pkg *types.Package) string { return pkg.Name() }

// packageLines writes every exported name of a package a program
// imports.
func (w *apiWriter) packageLines(pkg *types.Package) {
	scope := pkg.Scope()
	for _, name := range scope.Names() {
		obj := scope.Lookup(name)
		if !obj.Exported() {
			continue
		}
		head := "go " + where(pkg) + " "
		switch obj := obj.(type) {
		case *types.Const:
			w.add(head+"const "+name, w.text(obj.Type())+" = "+obj.Val().ExactString())
		case *types.Var:
			w.add(head+"var "+name, w.text(obj.Type()))
		case *types.Func:
			w.add(head+"func "+name, w.text(bare(obj.Type().(*types.Signature))))
		case *types.TypeName:
			if obj.IsAlias() {
				// Another name for a type: the type it names says its form,
				// under its own package when it is the engine's.
				w.add(head+"type "+name, "= "+w.text(types.Unalias(obj.Type())))
				continue
			}
			w.seen[obj] = true
			w.typeLines(pkg, obj)
		}
	}
}

// typeLines writes the form of a type a package declares: what it is,
// its exported fields or the methods it asks for, and the exported
// methods it has.
func (w *apiWriter) typeLines(pkg *types.Package, tn *types.TypeName) {
	head := "go " + where(pkg) + " type " + tn.Name()
	named, isNamed := tn.Type().(*types.Named)
	if isNamed && named.TypeParams().Len() > 0 {
		head += "[" + w.text(named.TypeParams().At(0).Constraint()) + "…]"
	}
	switch under := tn.Type().Underlying().(type) {
	case *types.Struct:
		w.add(head, "struct")
		for i := 0; i < under.NumFields(); i++ {
			f := under.Field(i)
			switch {
			case f.Embedded():
				w.add(head+" holds "+f.Name(), w.text(f.Type()))
			case f.Exported():
				w.add(head+" field "+f.Name(), w.text(f.Type()))
			}
		}
	case *types.Interface:
		w.add(head, "interface")
		for i := 0; i < under.NumMethods(); i++ {
			m := under.Method(i)
			if !m.Exported() {
				w.add(head+" asks for a method of the engine's own", "")
				continue
			}
			w.add(head+" asks for "+m.Name(), w.text(bare(m.Type().(*types.Signature))))
		}
		return
	default:
		w.add(head, w.text(under))
	}
	// The methods of the type, and of a pointer to it: a method a value
	// does not have is marked as the pointer's.
	value := types.NewMethodSet(tn.Type())
	pointer := types.NewMethodSet(types.NewPointer(tn.Type()))
	for i := 0; i < pointer.Len(); i++ {
		m := pointer.At(i).Obj().(*types.Func)
		if !m.Exported() {
			continue
		}
		form := w.text(bare(m.Type().(*types.Signature)))
		if value.Lookup(m.Pkg(), m.Name()) == nil {
			form = "on a pointer, " + form
		}
		w.add(head+" method "+m.Name(), form)
	}
}

// add writes a line.
func (w *apiWriter) add(key, form string) {
	if form == "" {
		w.lines = append(w.lines, key)
		return
	}
	w.lines = append(w.lines, key+": "+form)
}

// text writes a type as Go code does, and notes the types of the
// engine's own that it names, so that their forms are listed too.
func (w *apiWriter) text(t types.Type) string {
	w.note(t, map[types.Type]bool{})
	return types.TypeString(t, qualify)
}

// note finds the named types of the engine's own inside a type.
func (w *apiWriter) note(t types.Type, walked map[types.Type]bool) {
	if t == nil || walked[t] {
		return
	}
	walked[t] = true
	switch t := t.(type) {
	case *types.Alias:
		w.note(types.Unalias(t), walked)
		for i := 0; i < t.TypeArgs().Len(); i++ {
			w.note(t.TypeArgs().At(i), walked)
		}
	case *types.Named:
		tn := t.Origin().Obj()
		if pkg := tn.Pkg(); pkg != nil && strings.HasPrefix(pkg.Path(), module+"/") && !w.public[pkg.Path()] && !w.seen[tn] {
			w.seen[tn] = true
			w.queue = append(w.queue, tn)
		}
		for i := 0; i < t.TypeArgs().Len(); i++ {
			w.note(t.TypeArgs().At(i), walked)
		}
	case *types.Pointer:
		w.note(t.Elem(), walked)
	case *types.Slice:
		w.note(t.Elem(), walked)
	case *types.Array:
		w.note(t.Elem(), walked)
	case *types.Chan:
		w.note(t.Elem(), walked)
	case *types.Map:
		w.note(t.Key(), walked)
		w.note(t.Elem(), walked)
	case *types.Signature:
		w.note(t.Params(), walked)
		w.note(t.Results(), walked)
	case *types.Tuple:
		for i := 0; i < t.Len(); i++ {
			w.note(t.At(i).Type(), walked)
		}
	case *types.Struct:
		for i := 0; i < t.NumFields(); i++ {
			if f := t.Field(i); f.Exported() || f.Embedded() {
				w.note(f.Type(), walked)
			}
		}
	case *types.Interface:
		for i := 0; i < t.NumMethods(); i++ {
			w.note(t.Method(i).Type(), walked)
		}
	}
}

// bare is a signature without the names of what it takes and answers: a
// name there is no part of the form.
func bare(sig *types.Signature) *types.Signature {
	strip := func(t *types.Tuple) *types.Tuple {
		vars := make([]*types.Var, t.Len())
		for i := 0; i < t.Len(); i++ {
			vars[i] = types.NewParam(token.NoPos, nil, "", t.At(i).Type())
		}
		return types.NewTuple(vars...)
	}
	return types.NewSignatureType(nil, nil, nil, strip(sig.Params()), strip(sig.Results()), sig.Variadic())
}
