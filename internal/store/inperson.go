package store

import (
	"github.com/FadoDB/fadodb/internal/model"
)

// A step taken in person (ADR-0124): a class, a state and a transition
// may say that their steps are taken by the people the lines name, and
// by nobody who acts for them. The word is asked beside the rules of the
// class, never in their place: it refuses a caller that acts for
// somebody, a substitute or a person's own agent, and asks nothing of a
// caller that acts for itself. It is asked when the command is given;
// what a commit queued, and what the engine does by itself, act for
// nobody new and are not asked again (item 6).

// inPersonKept says whether the step a command takes is kept in person:
// the transition's own word, the state's, then the class's (item 2). A
// create takes the class's word, a change of a document the word of the
// state it is in (item 3).
func inPersonKept(c *class, t *model.Transition, op op, state string) bool {
	cls := c.cls
	switch {
	case t != nil:
		return cls.InPersonTransition(t, state)
	case op == opCreate:
		return cls.InPerson
	}
	return cls.InPersonState(state)
}

// checkInPerson refuses a command whose caller acts for somebody, where
// its step is kept in person (ADR-0124, item 3), with forbidden at the
// caller's "for" and the place in the class that says it (item 5). A
// preview reports it under its errors and goes on, as it does a rule.
func (s *Store) checkInPerson(c *class, t *model.Transition, state string, cmd *command, res *result) *Error {
	p := cmd.o.principal
	if p.For == "" || !asksRules(cmd) || cmd.internal || !inPersonKept(c, t, cmd.op, state) {
		return nil
	}
	e := inPersonRefusal(c, t, cmd.op, state, p)
	if !cmd.preview || res == nil {
		return e
	}
	res.errs = append(res.errs, e)
	return nil
}

// inPersonRefusal is the refusal of a step kept in person: who acts for
// whom, what they may not do, and in the hint the place of the word and
// who takes the step.
func inPersonRefusal(c *class, t *model.Transition, op op, state string, p Principal) *Error {
	cls := c.cls
	var what, step string
	switch {
	case t != nil:
		what, step = "take "+t.Name, t.Name+" is taken in person"
	case op == opCreate:
		what, step = "create a document of "+cls.Name, "a document of "+cls.Name+" is created in person"
	case op == opDelete:
		what, step = "delete a document of "+cls.Name+" in "+state, "a document of "+cls.Name+" in "+state+" is changed in person"
	default:
		what, step = "change a document of "+cls.Name+" in "+state, "a document of "+cls.Name+" in "+state+" is changed in person"
	}
	where := cls.InPersonPlace(t, state)
	if t == nil && op == opCreate {
		where = "/in_person"
	}
	e := hintf(CodeForbidden, "", who(p)+", acting for "+p.For+", may not "+what+": "+step,
		p.For+" takes it themselves; the class says so at "+where)
	e.Path = "/principal/for"
	return e
}
