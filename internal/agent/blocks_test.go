package agent

import (
	"strings"
	"testing"
)

func TestBlocks(t *testing.T) {
	fence := "```"
	cases := []struct {
		name string
		text string
		want []Block
	}{
		{
			name: "no block",
			text: "The class is defined. Nothing more to do.",
		},
		{
			name: "one block",
			text: "I read the class first.\n\n" + fence + "do\n{\"command\": \"get_class\", \"args\": {\"name\": \"Expense\"}}\n" + fence + "\n",
			want: []Block{{Command: "get_class", Args: []byte(`{"name": "Expense"}`)}},
		},
		{
			name: "two blocks keep their order",
			text: fence + "do\n{\"command\": \"validate_class\", \"args\": {\"definition\": {}}}\n" + fence + "\nthen\n" + fence + "do\n{\"command\": \"whoami\"}\n" + fence,
			want: []Block{
				{Command: "validate_class", Args: []byte(`{"definition": {}}`)},
				{Command: "whoami", Args: []byte(`{}`)},
			},
		},
		{
			name: "a block over several lines",
			text: fence + "do\n{\n  \"command\": \"create\",\n  \"args\": {\"class\": \"Expense\",\n    \"values\": {\"amount\": \"12.50\"}}\n}\n" + fence,
			want: []Block{{Command: "create", Args: []byte("{\"class\": \"Expense\",\n    \"values\": {\"amount\": \"12.50\"}}")}},
		},
		{
			name: "a block of another kind is no command",
			text: fence + "json\n{\"command\": \"delete\", \"args\": {}}\n" + fence,
		},
		{
			name: "a do block shown inside a longer fence is an example",
			text: "````\n" + fence + "do\n{\"command\": \"delete\", \"args\": {}}\n" + fence + "\n````\n",
		},
		{
			name: "a block left open runs nothing",
			text: "First:\n" + fence + "do\n{\"command\": \"whoami\"}\n" + fence + "\nthen\n" + fence + "do\n{\"command\": \"define_class\", \"args\": {\"definition\": {\"name\": \"Inv",
			want: []Block{
				{Command: "whoami", Args: []byte(`{}`)},
				{Err: "not closed"},
			},
		},
		{
			name: "another kind left open hides what follows",
			text: fence + "json\n{\"a\": 1}\n" + fence + "do\n{\"command\": \"whoami\"}\n",
		},
		{
			name: "no JSON",
			text: fence + "do\nget_class Expense\n" + fence,
			want: []Block{{Err: "no JSON object"}},
		},
		{
			name: "no command",
			text: fence + "do\n{\"args\": {}}\n" + fence,
			want: []Block{{Err: "names no command"}},
		},
		{
			name: "a member the block does not take",
			text: fence + "do\n{\"command\": \"whoami\", \"for\": \"olga\"}\n" + fence,
			want: []Block{{Err: "no JSON object"}},
		},
		{
			name: "two objects in one block",
			text: fence + "do\n{\"command\": \"whoami\"}\n{\"command\": \"version\"}\n" + fence,
			want: []Block{{Err: "more than one"}},
		},
		{
			name: "args that are no object",
			text: fence + "do\n{\"command\": \"get_class\", \"args\": \"Expense\"}\n" + fence,
			want: []Block{{Command: "get_class", Err: "not an object"}},
		},
		{
			name: "the kind is the first word after the fence",
			text: fence + "do now\n{\"command\": \"whoami\"}\n" + fence + "\n" + fence + "done\n{\"command\": \"version\"}\n" + fence,
			want: []Block{{Command: "whoami", Args: []byte(`{}`)}},
		},
		{
			name: "windows line ends",
			text: fence + "do\r\n{\"command\": \"whoami\"}\r\n" + fence + "\r\n",
			want: []Block{{Command: "whoami", Args: []byte(`{}`)}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Blocks(c.text)
			if len(got) != len(c.want) {
				t.Fatalf("got %d blocks, want %d: %+v", len(got), len(c.want), got)
			}
			for i, w := range c.want {
				g := got[i]
				if g.Command != w.Command {
					t.Errorf("block %d: command %q, want %q", i, g.Command, w.Command)
				}
				if w.Err == "" {
					if g.Err != "" {
						t.Errorf("block %d: refused with %q", i, g.Err)
					}
					if string(g.Args) != string(w.Args) {
						t.Errorf("block %d: args %s, want %s", i, g.Args, w.Args)
					}
					continue
				}
				if !strings.Contains(g.Err, w.Err) {
					t.Errorf("block %d: refusal %q, want one that says %q", i, g.Err, w.Err)
				}
			}
		})
	}
}
