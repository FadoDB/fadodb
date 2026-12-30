package model

import (
	"encoding/json"
	"strings"
	"testing"
)

// agentClass is a class with the states draft, coding and done, and
// what stands under "agent" of its states.
func agentClass(agent string) string {
	return `{"name": "Invoice",
 "variables": {"number": {"type": "text"}, "cost_centre": {"type": "text"}},
 "states": {"initial": "draft", "list": ["draft", "coding", "done"], "final": ["done"]` + agent + `},
 "transitions": [
   {"name": "file",  "from": "draft",  "to": "coding"},
   {"name": "coded", "from": "coding", "to": "done"}
 ],
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}`
}

// A state says what an agent is asked to do there (ADR-0143, item 1):
// the class keeps the words by the state's name, and a state left out
// is no agent's.
func TestAgentState_TheClassKeepsTheInstruction(t *testing.T) {
	cls, diags := Define([]byte(agentClass(`, "agent": {"coding": {"instruction": "Choose the cost centre, then take coded."}}`)), nil)
	if diags.Refuses() {
		t.Fatalf("the class is refused:\n%s", diags.Error())
	}
	got, ok := cls.AgentState("coding")
	if !ok || got.Instruction != "Choose the cost centre, then take coded." {
		t.Errorf("coding: %+v, %v", got, ok)
	}
	if _, ok := cls.AgentState("draft"); ok {
		t.Error("draft has no instruction, and is answered as an agent's")
	}
	// The word is part of the definition as it is answered and carried
	// (item 6).
	text, err := json.Marshal(cls.Def)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), `"agent":{"coding":{"instruction":"Choose the cost centre, then take coded."}}`) {
		t.Errorf("the definition as it is answered leaves the word out: %s", text)
	}

	plain, diags := Define([]byte(agentClass(``)), nil)
	if diags.Refuses() {
		t.Fatalf("the class without the word is refused:\n%s", diags.Error())
	}
	if _, ok := plain.AgentState("coding"); ok || plain.States.Agent != nil {
		t.Error("a class without the word has a state an agent works")
	}
	text, _ = json.Marshal(plain.Def)
	if strings.Contains(string(text), `"agent"`) {
		t.Errorf("a class without the word is answered with it: %s", text)
	}
	free, diags := Define([]byte(`{"name": "Sum", "variables": {"a": {"type": "int"}}}`), nil)
	if diags.Refuses() {
		t.Fatalf("a class without states is refused:\n%s", diags.Error())
	}
	if _, ok := free.AgentState("coding"); ok {
		t.Error("a class without states has a state an agent works")
	}
}

// What is refused when the class is defined (ADR-0143, item 5).
func TestAgentState_Checked(t *testing.T) {
	long := strings.Repeat("a", maxWords+1)
	cases := []struct{ name, agent, code, path string }{
		{"a state the class does not have", `, "agent": {"gone": {"instruction": "Do it."}}`, CodeUnknownState, "/states/agent/gone"},
		{"an instruction left out", `, "agent": {"coding": {}}`, CodeBadValue, "/states/agent/coding/instruction"},
		{"a blank instruction", `, "agent": {"coding": {"instruction": "  \n "}}`, CodeBadValue, "/states/agent/coding/instruction"},
		{"an entry that is null", `, "agent": {"coding": null}`, CodeBadValue, "/states/agent/coding/instruction"},
		{"an instruction past the limit", `, "agent": {"coding": {"instruction": "` + long + `"}}`, CodeBadValue, "/states/agent/coding/instruction"},
		{"a member it does not have", `, "agent": {"coding": {"instruction": "Do it.", "who": "ap-agent"}}`, CodeBadJSON, ""},
		{"an instruction that is no text", `, "agent": {"coding": {"instruction": 5}}`, CodeBadJSON, ""},
		{"a word that is no object", `, "agent": ["coding"]`, CodeBadJSON, ""},
	}
	for _, tc := range cases {
		expectDiag(t, tc.name, agentClass(tc.agent), tc.code, tc.path)
	}
	// An instruction at the limit is taken.
	if _, diags := Define([]byte(agentClass(`, "agent": {"coding": {"instruction": "`+long[1:]+`"}}`)), nil); diags.Refuses() {
		t.Errorf("an instruction at the limit is refused:\n%s", diags.Error())
	}
}

// The check says nothing of the process (ADR-0143, items 3 to 5): a
// state with an instruction is taken whoever its lines name, with or
// without a way out, final or not, and it adds no note.
func TestAgentState_NothingIsAskedOfTheProcess(t *testing.T) {
	for name, src := range map[string]string{
		"lines that name people alone": `{"name": "Invoice", "variables": {"n": {"type": "text"}},
 "states": {"initial": "draft", "list": ["draft", "coding"], "agent": {"coding": {"instruction": "Code it."}}},
 "transitions": [{"name": "file", "from": "draft", "to": "coding"}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "USERKIND() = \"person\"", "delete": "FALSE", "transition": {"file": "USERKIND() = \"person\""}}}`,
		"a state nothing leaves": `{"name": "Invoice", "variables": {"n": {"type": "text"}},
 "states": {"initial": "coding", "list": ["coding"], "agent": {"coding": {"instruction": "Code it."}}},
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}`,
		"a final state": `{"name": "Invoice", "variables": {"n": {"type": "text"}},
 "states": {"initial": "draft", "list": ["draft", "done"], "final": ["done"], "agent": {"done": {"instruction": "File it away."}}},
 "transitions": [{"name": "finish", "from": "draft", "to": "done"}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}`,
	} {
		with, diags := Define([]byte(src), nil)
		if diags.Refuses() {
			t.Errorf("%s: refused:\n%s", name, diags.Error())
			continue
		}
		without := strings.Replace(src, `, "agent": {"coding": {"instruction": "Code it."}}`, ``, 1)
		without = strings.Replace(without, `, "agent": {"done": {"instruction": "File it away."}}`, ``, 1)
		_, plain := Define([]byte(without), nil)
		if len(diags) != len(plain) {
			t.Errorf("%s: the word adds a finding: with it\n%s\nwithout it\n%s", name, diags.Error(), plain.Error())
		}
		if with.States.Agent == nil {
			t.Errorf("%s: the word is not kept", name)
		}
	}
}

// Giving a state an instruction, changing it or taking it away is a
// change of behaviour, as a description's is, and of no variable: the
// documents a class holds are asked nothing (ADR-0143, item 5).
func TestAgentState_AChangeOfTheWordAsksNothingOfDocuments(t *testing.T) {
	define := func(agent string) *Class {
		cls, diags := Define([]byte(agentClass(agent)), nil)
		if diags.Refuses() {
			t.Fatalf("refused:\n%s", diags.Error())
		}
		return cls
	}
	plain := define(``)
	one := define(`, "agent": {"coding": {"instruction": "Code it."}}`)
	other := define(`, "agent": {"coding": {"instruction": "Code it, and say why."}}`)
	for name, pair := range map[string][2]*Class{"given": {plain, one}, "changed": {one, other}, "taken away": {one, plain}} {
		changes := Diff(pair[0], pair[1])
		if len(changes) != 1 || changes[0].Kind != ChangeBehaviour {
			t.Errorf("an instruction %s: %+v, want one change of behaviour", name, changes)
		}
	}
	if changes := Diff(one, define(`, "agent": {"coding": {"instruction": "Code it."}}`)); len(changes) != 0 {
		t.Errorf("the same word: %+v", changes)
	}
}
