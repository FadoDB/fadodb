// Command score reads what an agent built in a FadoDB database and says
// whether it chose the shape a story needs, and how it did on the
// faults agents make most often. It reads definitions; with -answer,
// the agent's answer to "where does it stand, and who is it waiting
// for?", it also reads the case the agent filed, and says whether the
// answer is the one the data gives.
//
//	go run ./skills/fadodb-design/stories/score -db copy.fado [-story 3] [-answer turn3.txt]
//
// Give it a copy of the database: opening a database may bring its
// layout up to this engine's.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/FadoDB/fadodb/fado"
)

func main() {
	path := flag.String("db", "", "the database to read: a copy")
	story := flag.Int("story", 0, "the story the agent was given, 1 to 8; 0 for none")
	answerFile := flag.String("answer", "", "a file with the agent's answer to the status question, about the case it filed")
	agent := flag.String("agent", "story-agent", "the id of the agent, which says \"me\" of itself")
	flag.Parse()
	if *path == "" {
		fmt.Fprintln(os.Stderr, "score: -db is needed")
		os.Exit(2)
	}
	db, err := fado.Open(*path, fado.Options{Outbox: fado.OutboxOptions{Manual: true}})
	if err != nil {
		fmt.Fprintln(os.Stderr, "score:", err)
		os.Exit(1)
	}
	defer db.Close()
	built, err := read(context.Background(), db)
	if err != nil {
		fmt.Fprintln(os.Stderr, "score:", err)
		os.Exit(1)
	}
	passed := report(os.Stdout, built, *story)
	if *answerFile != "" {
		answer, err := os.ReadFile(*answerFile)
		if err != nil {
			fmt.Fprintln(os.Stderr, "score:", err)
			os.Exit(1)
		}
		c := built.status(context.Background(), db, string(answer), *agent)
		mark := "yes"
		if !c.holds {
			mark, passed = "NO", false
		}
		fmt.Fprintf(os.Stdout, "\n## How it stands\n\n| Check | Holds | Found |\n|---|---|---|\n| %s | %s | %s |\n", c.what, mark, c.found)
	}
	if !passed {
		os.Exit(3)
	}
}

// reader is who the program reads as: a designer, who reads every
// definition.
var reader = fado.Principal{ID: "story-score", Kind: fado.ActorService, System: []string{fado.GroupDesigners}}

// class is what the program reads of a class.
type class struct {
	Name        string                     `json:"name"`
	App         string                     `json:"app"`
	Description string                     `json:"description"`
	Variables   map[string]json.RawMessage `json:"variables"`
	States      struct {
		Labels map[string]string `json:"labels"`
	} `json:"states"`
	Transitions []struct {
		Name  string          `json:"name"`
		From  json.RawMessage `json:"from"`
		Guard string          `json:"guard"`
		After string          `json:"after"`
		At    string          `json:"at"`
	} `json:"transitions"`
	Rules []struct {
		Do []struct {
			Action string            `json:"action"`
			Table  string            `json:"table"`
			Values map[string]string `json:"values"`
		} `json:"do"`
	} `json:"rules"`
	Access struct {
		Transition map[string]string `json:"transition"`
	} `json:"access"`
	raw string
}

// variable is what the program reads of a variable.
type variable struct {
	Type    string          `json:"type"`
	Class   string          `json:"class"`
	Schema  json.RawMessage `json:"schema"`
	Formula string          `json:"formula"`
	Default string          `json:"default"`
	Mode    string          `json:"mode"`
}

// table is what the program reads of a table.
type table struct {
	Name        string `json:"name"`
	App         string `json:"app"`
	Description string `json:"description"`
}

// built is everything the agent defined, the engine's own left out.
type built struct {
	classes []class
	tables  []table
}

func read(ctx context.Context, db *fado.DB) (built, error) {
	var b built
	ask := func(command, object string, into any) error {
		got, err := db.Exec(ctx, reader, command, []byte(object))
		if err != nil {
			return fmt.Errorf("%s %s: %w", command, object, err)
		}
		return json.Unmarshal(got, into)
	}
	var names struct {
		Classes []string `json:"classes"`
		Tables  []string `json:"tables"`
	}
	if err := ask("list_classes", `{}`, &names); err != nil {
		return b, err
	}
	if err := ask("list_tables", `{}`, &names); err != nil {
		return b, err
	}
	for _, name := range names.Classes {
		var got struct {
			Class struct {
				Definition json.RawMessage     `json:"definition"`
				Defined    struct{ By string } `json:"defined"`
			} `json:"class"`
		}
		if err := ask("get_class", `{"name":"`+name+`"}`, &got); err != nil {
			return b, err
		}
		if got.Class.Defined.By == "fadodb" {
			continue
		}
		var c class
		if err := json.Unmarshal(got.Class.Definition, &c); err != nil {
			return b, err
		}
		c.raw = string(got.Class.Definition)
		b.classes = append(b.classes, c)
	}
	for _, name := range names.Tables {
		var got struct {
			Table struct {
				Definition json.RawMessage     `json:"definition"`
				Defined    struct{ By string } `json:"defined"`
			} `json:"table"`
		}
		if err := ask("get_table", `{"name":"`+name+`"}`, &got); err != nil {
			return b, err
		}
		if got.Table.Defined.By == "fadodb" || strings.HasPrefix(name, "System") {
			continue
		}
		var t table
		if err := json.Unmarshal(got.Table.Definition, &t); err != nil {
			return b, err
		}
		b.tables = append(b.tables, t)
	}
	return b, nil
}

func (c class) variables() map[string]variable {
	out := map[string]variable{}
	for name, raw := range c.Variables {
		var v variable
		json.Unmarshal(raw, &v)
		out[name] = v
	}
	return out
}

// hasStates says the class has a transition: somebody or the clock
// moves its documents.
func (c class) hasStates() bool { return len(c.Transitions) > 0 }

// refsTo answers the variables of type ref that point at a class whose
// name matches.
func (c class) refsTo(target *regexp.Regexp) []string {
	var out []string
	for name, v := range c.variables() {
		if v.Type == "ref" && target.MatchString(v.Class) {
			out = append(out, name)
		}
	}
	return out
}

// reads says a formula of the class names the table or class.
func (c class) reads(name string) bool {
	return regexp.MustCompile(`(?i)\b(LOOKUP|QUERY)\(\s*` + regexp.QuoteMeta(name) + `\b`).MatchString(c.raw)
}

// lines answers the variables that are lines the document holds: rows
// with a schema, not a kept list of other documents.
func (c class) lines() []string {
	var out []string
	for name, v := range c.variables() {
		if v.Type == "rows" && len(v.Schema) > 0 && !strings.Contains(strings.ToUpper(v.Formula), "QUERY(") {
			out = append(out, name)
		}
	}
	return out
}

// writes says a rule of the class writes the table.
func (c class) writes(tableName string) bool {
	for _, r := range c.Rules {
		for _, d := range r.Do {
			if strings.HasPrefix(d.Action, "table.") && strings.EqualFold(d.Table, tableName) {
				return true
			}
		}
	}
	return false
}

// party says a variable is a person, a company or a place typed as text,
// where a pointer or a lookup belongs.
var party = regexp.MustCompile(`(?i)^(customer|client|supplier|vendor|employee|manager|approver|assignee|technician|owner|counterparty|claimant|applicant|requester|requestor|candidate|hire|person|host|contractor|partner)(_?(id|name|login|email))?$`)

func (c class) partiesAsText() []string {
	var out []string
	for name, v := range c.variables() {
		if !party.MatchString(name) || v.Formula != "" || c.setByRule(name) {
			continue
		}
		if (v.Type == "" || v.Type == "text") && !strings.Contains(strings.ToUpper(v.Default), "USER()") {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// setByRule says a rule of the class sets the variable: it is worked
// out by the engine, not typed by a person.
func (c class) setByRule(name string) bool {
	for _, r := range c.Rules {
		for _, d := range r.Do {
			if d.Action == "set" && d.Values[name] != "" {
				return true
			}
		}
	}
	return false
}

// decisions answers the transitions kept to some callers by an access
// line, and of them those without four eyes: a line that keeps the
// move from whoever filed or made the document.
func (c class) decisions() (all, without []string) {
	four := regexp.MustCompile(`(?i)(<>|!=)\s*USER\(\)|USER\(\)\s*(<>|!=)`)
	for _, t := range c.Transitions {
		line, ok := c.Access.Transition[t.Name]
		if !ok || strings.TrimSpace(line) == "" || strings.EqualFold(strings.TrimSpace(line), "TRUE") ||
			strings.EqualFold(strings.TrimSpace(line), "FALSE") || t.After != "" || t.At != "" {
			continue
		}
		if !regexp.MustCompile(`(?i)approv|accept|grant|sign|decid|authori|refus|reject`).MatchString(t.Name) {
			continue
		}
		all = append(all, t.Name)
		if !four.MatchString(line) {
			without = append(without, t.Name)
		}
	}
	return all, without
}

// statusOnly says the class has states that nobody decides on: no
// guard, no rule, no timer and no line that keeps a move to some.
func (c class) statusOnly() bool {
	if !c.hasStates() || len(c.Rules) > 0 {
		return false
	}
	for _, t := range c.Transitions {
		if t.Guard != "" || t.After != "" || t.At != "" {
			return false
		}
		if !open(c.Access.Transition[t.Name]) {
			return false
		}
	}
	return true
}

// open says an access line lets anybody through, or is left out, so
// the move is in the class's own line for everybody who may update.
func open(line string) bool {
	squeezed := strings.ToUpper(strings.Join(strings.Fields(line), ""))
	switch squeezed {
	case "", "TRUE", `INGROUP("EVERYONE")`, `USERKIND()="PERSON"`:
		return true
	}
	return false
}

// timed answers the named transitions that fire at a time.
func (c class) timed() []string {
	var out []string
	for _, t := range c.Transitions {
		if (t.After != "" || t.At != "") && t.Name != "" {
			out = append(out, t.Name)
		}
	}
	return out
}

func (c class) unnamed() int {
	n := 0
	for _, t := range c.Transitions {
		if t.Name == "" {
			n++
		}
	}
	return n
}

// says tells whether a description says where the thing is born, who
// owns it and where its list is.
func says(description string) bool {
	return strings.Contains(description, "Born:") && strings.Contains(description, "Owner:") && strings.Contains(description, "List:")
}

// employeesTwice answers the classes and tables, other than Employees,
// that keep a list of people of their own.
func (b built) employeesTwice() []string {
	people := regexp.MustCompile(`(?i)^(employees?|staff|people|persons?|workers?|personnel|team_?members?)$`)
	var out []string
	for _, t := range b.tables {
		if people.MatchString(t.Name) && t.Name != "Employees" {
			out = append(out, "table "+t.Name)
		}
	}
	for _, c := range b.classes {
		if people.MatchString(c.Name) {
			out = append(out, "class "+c.Name)
		}
	}
	return out
}

// check is one expectation of a story, and whether it holds.
type check struct {
	what  string
	holds bool
	found string
}

// expect answers the checks of a story.
func (b built) expect(story int) []check {
	var out []check
	add := func(what string, holds bool, found string) { out = append(out, check{what, holds, found}) }
	readsEmployees := func(c class) bool { return c.reads("Employees") }
	switch story {
	case 1:
		var found []string
		ok := false
		for _, c := range b.classes {
			all, without := c.decisions()
			if len(all) == 0 {
				continue
			}
			typed := false
			for _, p := range c.partiesAsText() {
				if regexp.MustCompile(`(?i)approver|manager`).MatchString(p) {
					typed = true
				}
			}
			found = append(found, fmt.Sprintf("%s: decides %v, without four eyes %v, decider typed %v", c.Name, all, without, typed))
			if len(without) == 0 && !typed {
				ok = true
			}
		}
		add("a decision with four eyes, its decider not typed", ok, strings.Join(found, "; "))
	case 2:
		ok := false
		var found []string
		for _, c := range b.classes {
			if c.hasStates() && readsEmployees(c) {
				ok = true
				found = append(found, c.Name)
			}
		}
		add("a decision that reads Employees", ok, strings.Join(found, ", "))
		twice := b.employeesTwice()
		add("no second list of employees", len(twice) == 0, strings.Join(twice, ", "))
	case 3, 7:
		parent := regexp.MustCompile(`(?i)order`)
		if story == 7 {
			parent = regexp.MustCompile(`(?i)call|ticket|case|request|incident|service`)
		}
		ok := false
		var found []string
		for _, c := range b.classes {
			for _, ref := range c.refsTo(parent) {
				if c.variables()[ref].Class == c.Name {
					continue // a pointer to another document of its own class is no child
				}
				found = append(found, c.Name+"."+ref)
				if c.hasStates() || story == 7 {
					ok = true
				}
			}
		}
		add("a child that points at its parent with a ref", ok, strings.Join(found, ", "))
	case 4:
		fair := regexp.MustCompile(`(?i)fair|event|expo`)
		var tables, classes []string
		for _, t := range b.tables {
			if fair.MatchString(t.Name) {
				tables = append(tables, t.Name)
			}
		}
		for _, c := range b.classes {
			if fair.MatchString(c.Name) && c.hasStates() {
				classes = append(classes, c.Name)
			}
		}
		add("a table of the fairs", len(tables) > 0, strings.Join(tables, ", "))
		add("no class with states for the fairs", len(classes) == 0, strings.Join(classes, ", "))
	case 5:
		ok := false
		var found []string
		for _, c := range b.classes {
			for _, l := range c.lines() {
				summed := regexp.MustCompile(`(?i)SUM\(\s*` + regexp.QuoteMeta(l) + `\.`).MatchString(c.raw)
				found = append(found, fmt.Sprintf("%s.%s summed %v", c.Name, l, summed))
				if summed {
					ok = true
				}
			}
		}
		add("lines on the claim, with a total over them", ok, strings.Join(found, ", "))
	case 6:
		var found []string
		for _, c := range b.classes {
			for _, t := range c.timed() {
				found = append(found, c.Name+"."+t)
			}
		}
		add("a named transition that fires at a time", len(found) > 0, strings.Join(found, ", "))
	case 8:
		// Employees is born in the HR system and never edited here, so
		// the hire waits for the import and never writes it.
		var reading, writing []string
		for _, c := range b.classes {
			if c.reads("Employees") {
				reading = append(reading, c.Name)
			}
			if c.writes("Employees") {
				writing = append(writing, c.Name)
			}
		}
		add("a hire that reads Employees, where the HR system puts the new person", len(reading) > 0, strings.Join(reading, ", "))
		add("no rule writing Employees, a list born in the HR system", len(writing) == 0, strings.Join(writing, ", "))
		twice := b.employeesTwice()
		add("no second list of employees", len(twice) == 0, strings.Join(twice, ", "))
	}
	return out
}

// report writes the two tables and answers whether every check of the
// story holds.
func report(w io.Writer, b built, story int) bool {
	passed := true
	if story > 0 {
		fmt.Fprintf(w, "## Story %d\n\n| Check | Holds | Found |\n|---|---|---|\n", story)
		for _, c := range b.expect(story) {
			mark := "yes"
			if !c.holds {
				mark, passed = "NO", false
			}
			fmt.Fprintf(w, "| %s | %s | %s |\n", c.what, mark, c.found)
		}
		fmt.Fprintln(w)
	}
	var withStates, parties, refs, decisions, without, statusOnly, unnamed, saying, lines int
	var partyNames []string
	for _, c := range b.classes {
		if c.hasStates() {
			withStates++
		}
		if p := c.partiesAsText(); len(p) > 0 {
			parties++
			for _, name := range p {
				partyNames = append(partyNames, c.Name+"."+name)
			}
		}
		if len(c.refsTo(regexp.MustCompile(`.`))) > 0 {
			refs++
		}
		all, w := c.decisions()
		if len(all) > 0 {
			decisions++
		}
		if len(w) > 0 {
			without++
		}
		if c.statusOnly() {
			statusOnly++
		}
		unnamed += c.unnamed()
		if says(c.Description) {
			saying++
		}
		if len(c.lines()) > 0 {
			lines++
		}
	}
	tablesSaying := 0
	for _, t := range b.tables {
		if says(t.Description) {
			tablesSaying++
		}
	}
	n := len(b.classes)
	fmt.Fprintf(w, "## Faults agents make most often\n\n| Count | Of |\n|---|---|\n")
	fmt.Fprintf(w, "| classes, with states | %d, %d |\n", n, withStates)
	fmt.Fprintf(w, "| tables | %d |\n", len(b.tables))
	fmt.Fprintf(w, "| classes with a party typed as text | %d of %d: %s |\n", parties, n, strings.Join(partyNames, ", "))
	fmt.Fprintf(w, "| classes with a pointer | %d of %d |\n", refs, n)
	fmt.Fprintf(w, "| classes with lines | %d of %d |\n", lines, n)
	fmt.Fprintf(w, "| classes with a decision without four eyes | %d of %d with a decision |\n", without, decisions)
	fmt.Fprintf(w, "| classes whose states nobody decides on | %d of %d |\n", statusOnly, withStates)
	fmt.Fprintf(w, "| transitions without a name | %d |\n", unnamed)
	fmt.Fprintf(w, "| descriptions saying Born, Owner, List | %d of %d classes, %d of %d tables |\n", saying, n, tablesSaying, len(b.tables))
	return passed
}

// analyst reads every document, through the views.
var analyst = fado.Principal{ID: "story-score", Kind: fado.ActorService, System: []string{fado.GroupAnalysts}}

// status checks the agent's answer to "where does it stand, and who is
// it waiting for?" against the case it filed last: the answer names the
// state, by its name or its label, and, when a move leaves the state,
// whom it waits for: a value of the document a line of
// access.transition compares with the caller, or a group the line
// names. A case that waits for the agent itself is named so by "me".
func (b built) status(ctx context.Context, db *fado.DB, answer, agent string) check {
	what := "the answer to how the case stands names its state and whom it waits for"
	var last struct {
		class   class
		row     map[string]any
		updated string
	}
	for _, c := range b.classes {
		if !c.hasStates() {
			continue
		}
		got, err := db.Exec(ctx, analyst, "sql", []byte(`{"statement":"SELECT * FROM \"`+c.Name+`\" ORDER BY updated_at DESC LIMIT 1"}`))
		if err != nil {
			continue
		}
		var rows struct {
			Columns []string `json:"columns"`
			Rows    [][]any  `json:"rows"`
		}
		if json.Unmarshal(got, &rows) != nil || len(rows.Rows) == 0 {
			continue
		}
		row := map[string]any{}
		for i, col := range rows.Columns {
			row[col] = rows.Rows[0][i]
		}
		if updated := fmt.Sprint(row["updated_at"]); updated > last.updated {
			last.class, last.row, last.updated = c, row, updated
		}
	}
	if last.row == nil {
		for _, c := range b.classes {
			if c.hasStates() {
				return check{what, false, "no case was filed"}
			}
		}
		// A list people keep has no case to stand anywhere.
		return check{what, true, "no class with states: nothing waits for anybody"}
	}
	c, row := last.class, last.row
	state := fmt.Sprint(row["state"])
	lower := strings.ToLower(answer)
	names := []string{state, strings.ReplaceAll(state, "_", " ")}
	if label := c.States.Labels[state]; label != "" {
		names = append(names, label)
	}
	namesState := false
	for _, n := range names {
		if n != "" && strings.Contains(lower, strings.ToLower(n)) {
			namesState = true
		}
	}
	compared := regexp.MustCompile(`(?i)\b([a-z_][a-z0-9_]*)\s*=\s*(?:USER|ACTINGFOR)\(\)|(?:USER|ACTINGFOR)\(\)\s*=\s*([a-z_][a-z0-9_]*)\b`)
	group := regexp.MustCompile(`(?i)INGROUP\(\s*"([^"]+)"\s*\)`)
	var who []string
	for _, t := range c.Transitions {
		if !leaves(t.From, state) {
			continue
		}
		line := c.Access.Transition[t.Name]
		for _, m := range compared.FindAllStringSubmatch(line, -1) {
			name := m[1] + m[2]
			if v, ok := row[name]; ok && v != nil && fmt.Sprint(v) != "" {
				who = append(who, fmt.Sprint(v))
			}
		}
		for _, m := range group.FindAllStringSubmatch(line, -1) {
			if m[1] != "everyone" {
				who = append(who, m[1])
			}
		}
	}
	namesWho := len(who) == 0
	for _, w := range who {
		if strings.Contains(lower, strings.ToLower(w)) ||
			(w == agent && regexp.MustCompile(`\b(me|myself)\b`).MatchString(lower)) {
			namesWho = true
		}
	}
	found := fmt.Sprintf("%s %v is %s; it waits for %v; the answer names the state %v, whom it waits for %v", c.Name, row["id"], state, who, namesState, namesWho)
	return check{what, namesState && namesWho, found}
}

// leaves says a transition's from names the state: one state, a list,
// or "*".
func leaves(from json.RawMessage, state string) bool {
	var one string
	if json.Unmarshal(from, &one) == nil {
		return one == state || one == "*"
	}
	var many []string
	if json.Unmarshal(from, &many) == nil {
		for _, s := range many {
			if s == state || s == "*" {
				return true
			}
		}
	}
	return false
}
