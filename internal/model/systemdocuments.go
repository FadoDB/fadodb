package model

import "github.com/FadoDB/fadodb/internal/formula"

// SystemDocuments is the name of the list over every class (ADR-0135):
// one row for each document of each class that has states, but the
// engine's own classes, with what every document has and no variable of
// any class. It is no table and no class: nothing of it is stored, and
// what it holds depends on who reads it, since each class's read rule
// decides which of its documents the reader gets. So it is read where
// somebody reads: by a live variable, as the source of its QUERY or of a
// LOOKUP, and by the commands query and count. A class or a table of the
// database's own that has the name from before this engine keeps it, and
// the list is left out of that database.
const SystemDocuments = "SystemDocuments"

// The columns SystemDocuments has beside the system columns of a
// document: the class and the app the document belongs to, and whether
// its state is a final one.
const (
	DocumentsClassColumn = "class"
	DocumentsAppColumn   = "app"
	DocumentsFinished    = "finished"
)

// DocumentsClass is SystemDocuments as the filter compiler and a formula
// see it: a class whose documents are those of every class, with the
// system columns every document has and three variables. It has no read
// rule and no rights of its own, since those of the class of each
// document decide.
func DocumentsClass() *Class { return documentsClass }

var documentsClass = func() *Class {
	cls := &Class{Name: SystemDocuments, App: SystemApp, Def: &Definition{Name: SystemDocuments}, byName: map[string]*Variable{}, byCaller: map[string]bool{}}
	for _, f := range []formula.Field{
		{Name: DocumentsClassColumn, Type: formula.Scalar(formula.KindText)},
		{Name: DocumentsAppColumn, Type: formula.Scalar(formula.KindText)},
		{Name: DocumentsFinished, Type: formula.Scalar(formula.KindBool)},
	} {
		v := &Variable{Name: f.Name, Type: f.Type, Def: &VariableDef{}}
		cls.Variables = append(cls.Variables, v)
		cls.byName[upper(f.Name)] = v
		cls.Columns = append(cls.Columns, Column{Name: f.Name, Type: f.Type, Variable: f.Name, Path: f.Name})
	}
	return cls
}()

// documentsReader is why a value that is kept, and a decision, do not
// read SystemDocuments, and documentsLive what does.
const (
	documentsReader = SystemDocuments + " lists the documents its reader may read, so it stands only in a live variable: a value that is kept, or that a decision reads, may not depend on who looks (ADR-0135)"
	documentsLive   = `make the variable live, with "mode": "live", or read the documents of one class by its name`
)

// documentsSource is SystemDocuments as a LOOKUP reads it. An id is one
// document's in its class alone, so the class orders beside it.
func documentsSource() *formula.Source {
	src := documentsClass.Source()
	src.Key = []string{"id", DocumentsClassColumn}
	src.Reader = true
	return src
}

// SystemDocumentsDefinition describes the list over every class as
// get_table answers it: a table of the engine's by its shape, whose rows
// the commands query and live answer.
func SystemDocumentsDefinition() []byte { return []byte(systemDocumentsJSON) }

const systemDocumentsJSON = `{"name":"SystemDocuments","app":"System","label":"Documents","description":"The documents of every class that has states, one row each, but those of the engine's own classes: each reader gets the documents the read rule of each class gives them. Read it with query or count, naming SystemDocuments as the class, or list it in a live variable.",` +
	`"columns":{"class":{"type":"text"},"app":{"type":"text"},"id":{"type":"text"},"title":{"type":"text"},"state":{"type":"text"},"finished":{"type":"bool"},"version":{"type":"number"},` +
	`"created_at":{"type":"datetime"},"updated_at":{"type":"datetime"},"state_entered_at":{"type":"datetime"},` +
	`"created_by":{"type":"text"},"updated_by":{"type":"text"},"state_entered_by":{"type":"text"}},"key":["class","id"],"access":{"read":"TRUE"}}`
