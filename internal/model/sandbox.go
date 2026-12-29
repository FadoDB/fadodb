package model

import (
	"strings"

	"github.com/FadoDB/fadodb/internal/formula"
)

// What a sandbox gets beside the definitions (ADR-0137): a class says
// that its documents are part of the design of an app, as the screens of
// one are, and a table says that its rows go along.

// DesignOfForm is said with a design_of that names no such variable.
const DesignOfForm = `name the variable that says the app, of the type definition, as {"design_of": "app"}, or of the type text`

// compileDesignOf finds the variable that says whose design a document of
// the class is part of: one that is stored, and that holds an app as the
// type definition writes it, app:Expenses, or its name as text.
func compileDesignOf(c *collector, cls *Class, name string) *Variable {
	if name == "" {
		return nil
	}
	v := cls.byName[strings.ToUpper(name)]
	switch {
	case v == nil:
		c.hint(CodeUnknownVariable, "/design_of", "design_of names "+quote(name)+", which is no variable of the class", DesignOfForm)
		return nil
	case v.Live():
		c.hint(CodeNotAllowed, "/design_of", v.Name+" is live and kept nowhere, so it cannot say whose design a document is part of", DesignOfForm)
		return nil
	case v.Type.Kind != formula.KindText && v.Type.Kind != formula.KindNull:
		c.hint(CodeBadValue, "/design_of", v.Name+" is a "+v.Type.String()+", and names no app", DesignOfForm)
		return nil
	}
	return v
}
