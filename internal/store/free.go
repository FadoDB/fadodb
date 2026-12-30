package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"
)

// A free class is one a person makes in an app without being a designer
// (ADR-0142). The app says who may, under classes.define, and the model
// holds such a class to what is safe whoever wrote it. Here is who may
// define, change and remove one: its maker, while the app still lets
// them through, and the designers.

// person is who a caller is to a free class: the one it acts for, or
// itself. An agent that works for Ann makes Ann's class, and changes it.
func person(p Principal) string {
	if p.For != "" {
		return p.For
	}
	return p.ID
}

// makerSQL finds who defined the first version a class has had since a
// class of its name was last removed: the log of definitions keeps every
// version with who defined it and for whom, and a removal as a line of
// its own (ADR-0083, ADR-0133).
const makerSQL = "SELECT defined_by, defined_for FROM definitions WHERE what = ? AND name = ?" +
	" AND version > COALESCE((SELECT MAX(version) FROM definitions WHERE what = ? AND name = ?), 0) ORDER BY version LIMIT 1"

// makerOf answers the maker of a class (ADR-0142, item 5): the one who
// defined its first version, or the person an agent acted for when it
// did. It is empty for a class defined before the log of definitions was
// kept, which nobody but a designer changes.
func (s *Store) makerOf(ctx context.Context, name string) (string, error) {
	var by, acts sql.NullString
	err := s.db.QueryRowContext(ctx, makerSQL, DefinitionClass, name, DefinitionClass+removedSuffix, name).Scan(&by, &acts)
	switch {
	case err == sql.ErrNoRows:
		return "", nil
	case err != nil:
		return "", storageErr("read who made the class", err)
	}
	if acts.String != "" {
		return acts.String, nil
	}
	return by.String, nil
}

// letsDefine asks the line of an app that says who may make a free class
// in it (ADR-0142, item 1): a list of groups holds when the caller is in
// any of them, a condition when it is TRUE. A condition that errors is
// FALSE, and an app that says nothing lets nobody through.
func (s *Store) letsDefine(a *app, p Principal, now int64) bool {
	if a == nil || a.Def.Classes == nil || a.Def.Classes.Who == nil {
		return false
	}
	rule := a.Def.Classes.Who
	evalCtx := contextOf(p, now)
	if rule.Groups != nil {
		for _, g := range rule.Groups {
			if evalCtx.InGroup(g) {
				return true
			}
		}
		return false
	}
	ev := s.reader()
	defer s.release(ev)
	ev.ctx = evalCtx
	val, err := ev.vm.Run(rule.Formula, nil, &ev.ctx)
	return err == nil && val.Truth()
}

// notADesigner is the refusal of work that is a designer's, with what a
// caller who is none may do instead.
func (s *Store) notADesigner(p Principal, more string) *Error {
	e := s.permits(workDesign, p)
	if e != nil && more != "" {
		e.Hint = more + "; " + e.Hint
	}
	return e
}

// notInDefine refuses a caller the app's line does not let through.
func notInDefine(p Principal, a *app, name string) *Error {
	hint := "the app " + name + " has no classes.define, so it has no free classes; a designer adds the line with define_app"
	if a != nil && a.Def.Classes != nil && a.Def.Classes.Who != nil {
		hint = "who may make a free class in " + a.Name + ": " + a.Def.Classes.Who.Src
	}
	e := hintf(CodeForbidden, "", who(p)+" may not make a free class in the app "+name, hint)
	e.Path = "/classes/define"
	return e
}

// freeHead is what is read of a definition before it is compiled: enough
// to say whether its caller may define it.
type freeHead struct {
	Name string `json:"name"`
	App  string `json:"app"`
	Free bool   `json:"free"`
}

// freeDefiner is the check of a definition call by a caller who is no
// designer (ADR-0142, items 5 and 6). Every definition of the call is a
// free class, in an app whose line lets the caller through; one under a
// name the database has is the next version of a free class the caller
// made. Anything else is refused before it is compiled, so that a
// finding tells such a caller nothing of a class that is not theirs. In
// a set the path of a refusal about one definition, its app's line or
// its name, starts with the position of that definition, as the path of
// a finding does. A refusal that names the system group is about the
// caller, and names the group alone, as it always has. The caller holds
// cmu.
func (s *Store) freeDefiner(ctx context.Context, datas [][]byte, set bool, by Principal) error {
	// A call that names nobody makes nothing, and neither does a caller
	// who talks to people outside the company (ADR-0127): such a caller
	// reads a class without its lines, and writes none.
	if by.ID == "" || by.Outside {
		return s.permits(workDesign, by)
	}
	now := s.now().Unix()
	for i, data := range datas {
		at := func(e *Error) error {
			if e == nil {
				return nil
			}
			if set && !strings.HasPrefix(e.Path, "/system/") {
				e.Path = "/" + strconv.Itoa(i) + e.Path
			}
			return e
		}
		var head freeHead
		if err := json.Unmarshal(data, &head); err != nil || !head.Free {
			// What does not read as a free class is a designer's to define.
			return at(s.notADesigner(by, `a class that says "free": true is made by whoever its app lets through`))
		}
		key := strings.ToUpper(head.Name)
		if old, ok := s.classes[key]; ok {
			if !old.cls.Free {
				e := hintf(CodeDuplicate, "", "a class "+old.cls.Name+" exists, and it is a designer's", "give the class another name")
				e.Path = "/name"
				return at(e)
			}
			maker, err := s.makerOf(ctx, old.cls.Name)
			if err != nil {
				return err
			}
			if maker == "" || maker != person(by) {
				return at(s.notTheMaker(by, old.cls.Name, maker))
			}
		} else if _, ok := s.tables[key]; ok {
			e := hintf(CodeDuplicate, "", "a table "+head.Name+" exists, and a class and a table share their names", "give the class another name")
			e.Path = "/name"
			return at(e)
		}
		if head.App == "" {
			// The compiler says what is missing, in its own words.
			continue
		}
		a, ok := s.apps[strings.ToUpper(head.App)]
		if !ok {
			continue // the compiler refuses an app the database does not have
		}
		if !s.letsDefine(a, by, now) {
			return at(notInDefine(by, a, a.Name))
		}
	}
	return nil
}

// notTheMaker refuses a caller who is neither the maker of a free class
// nor a designer (ADR-0142, item 6).
func (s *Store) notTheMaker(p Principal, class, maker string) *Error {
	hint := "the free class " + class + " has no maker on record, so only a designer changes it"
	if maker != "" {
		hint = "the free class " + class + " was made by " + maker + ": its maker and the designers change and remove it"
	}
	return s.notADesigner(p, hint)
}

// makerMay says whether a caller who is no designer may change, migrate
// or remove a class (ADR-0142, item 6): it is a free class, they made
// it, and its app still lets them make one. The caller holds cmu, or the
// writer's lock, under which nothing is defined.
func (s *Store) makerMay(ctx context.Context, c *class, p Principal) *Error {
	if p.in(GroupDesigners) {
		return nil
	}
	if c == nil || !c.cls.Free || p.ID == "" || p.Outside {
		return s.permits(workDesign, p)
	}
	maker, err := s.makerOf(ctx, c.cls.Name)
	if err != nil {
		return asError(err)
	}
	if maker == "" || maker != person(p) {
		return s.notTheMaker(p, c.cls.Name, maker)
	}
	a := s.apps[strings.ToUpper(c.cls.App)]
	if !s.letsDefine(a, p, s.now().Unix()) {
		return notInDefine(p, a, c.cls.App)
	}
	return nil
}

// ClassesThat lists the classes that are free, or that are not, of one
// app or of every app when app is empty, in the order they were defined
// (ADR-0142, item 10). A name that is no app is refused.
func (s *Store) ClassesThat(app string, free bool) ([]string, error) {
	s.cmu.RLock()
	defer s.cmu.RUnlock()
	if app != "" {
		if _, ok := s.apps[strings.ToUpper(app)]; !ok {
			return nil, s.noSuchApp(app)
		}
	}
	out := []string{}
	for _, name := range s.order {
		c, ok := s.classes[strings.ToUpper(name)]
		if !ok || c.cls.Free != free || app != "" && !strings.EqualFold(c.cls.App, app) {
			continue
		}
		out = append(out, name)
	}
	return out, nil
}

// isFree reports whether a class as it was written says it is free. The
// current version of a class is asked of the class as it is compiled;
// this is for a definition that is read back, whichever version it is.
func isFree(def []byte) bool {
	var head freeHead
	return json.Unmarshal(def, &head) == nil && head.Free
}
