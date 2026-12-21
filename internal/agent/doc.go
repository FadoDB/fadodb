// Package agent is the agent runner (ADR-0130): the program that runs
// the commands a document asks for.
//
// A class whose documents an agent works asks a model in a rule and
// gives the answer a state to wait in. The runner hears of a document
// that entered that state, claims it by a transition, runs the commands
// the answer asks for in blocks of the kind do, writes what each
// answered into the document and moves it on, so that the rule asks the
// model again.
//
// The runner is a caller as any other. It reaches a server only through
// the door for agents, holds no key of a model and calls no model. For a
// person it acts as that person's agent, with a pass the person gave it,
// and so never as more than the person. By itself it writes only in a
// sandbox, unless its settings say otherwise for a piece of work.
package agent
