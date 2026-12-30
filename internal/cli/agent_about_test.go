package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/agent"
)

// Work about a document (ADR-0143): the section of the chapter on the
// agent runner, played against a server. The invoice is the class of
// the guide "Give a state to an agent"; the class of the work and the
// settings are the chapter's.

// invoiceOfTheGuide is the class of the guide "Give a state to an
// agent", whole.
func invoiceOfTheGuide(t *testing.T) string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("..", "..", "docs", "manual", "guides", "a-state-an-agent-works.md"))
	if err != nil {
		t.Fatal(err)
	}
	page := strings.ReplaceAll(string(text), "\r\n", "\n")
	_, after, found := strings.Cut(page, "```json\n")
	if !found {
		t.Fatal("the guide shows no class")
	}
	class, _, found := strings.Cut(after, "\n```")
	if !found || !strings.Contains(class, `"name": "Invoice"`) || !strings.Contains(class, `"agent": {`) {
		t.Fatalf("the first block of the guide is not the invoice with its word:\n%s", class)
	}
	return class
}

// withoutTheWord takes the word agent out of the invoice.
func withoutTheWord(t *testing.T, class string) string {
	t.Helper()
	word := regexp.MustCompile(`(?s),\s*"agent": \{.*?\}\s*\}`).FindString(class)
	if word == "" {
		t.Fatal("the invoice does not hold the word where the test takes it out")
	}
	return strings.Replace(class, word, "", 1)
}

// aboutCase is the case of the section: Acme's server with the class of
// the work, the invoice, the accounts payable agent and Ann in finance.
type aboutCase struct {
	*errandsCase
	agentKey, annKey string
	invoice          string
}

// aboutAt starts the case. errand, when given, changes the class of the
// work before it is defined, and invoice the invoice.
func aboutAt(t *testing.T, model *scriptedModel, errand, invoice func(class string) string) *aboutCase {
	t.Helper()
	chapter := runnerChapter(t)
	c := errandsAt(t, model, func(string) string {
		class := blockOf(t, chapter, "the errand about a document")
		if errand != nil {
			class = errand(class)
		}
		return class
	})
	key := func(user string) string {
		var keyed struct {
			Key struct {
				Secret string `json:"secret"`
			} `json:"key"`
		}
		json.Unmarshal([]byte(c.olga("create_key", `{"user": "`+user+`", "label": "the case"}`)), &keyed)
		return keyed.Key.Secret
	}
	c.olga("create_user", `{"id": "ap-agent", "kind": "agent", "name": "Accounts payable agent"}`)
	c.olga("create_group", `{"name": "finance", "label": "Finance"}`)
	c.olga("create_user", `{"id": "ann", "kind": "person", "groups": ["finance"]}`)
	class := invoiceOfTheGuide(t)
	if invoice != nil {
		class = invoice(class)
	}
	c.olga("define_class", `{"definition": `+class+`}`)
	return &aboutCase{errandsCase: c, agentKey: key("ap-agent"), annKey: key("ann"), invoice: invoiceOfTheGuide(t)}
}

// aboutSettings are the settings of the section, for the server of the
// test.
func (c *aboutCase) aboutSettings(change func(text string) string) agent.Settings {
	c.t.Helper()
	text := blockOf(c.t, c.chapter, "the settings about a document")
	if !strings.Contains(text, c.addressOfTheChapter) {
		c.t.Fatalf("the settings of the section do not hold %s", c.addressOfTheChapter)
	}
	text = strings.Replace(text, c.addressOfTheChapter, c.base, 1)
	if change != nil {
		text = change(text)
	}
	set, err := agent.ReadSettings([]byte(text))
	if err != nil {
		c.t.Fatalf("the settings of the section: %v\n%s", err, text)
	}
	return set
}

func (c *aboutCase) as(key, command, object string) (int, string) {
	c.t.Helper()
	return ask(c.t, c.web, "POST", c.base+"/v1/"+command, key, object)
}

// files makes an invoice of Paper Mill as Dan and files it.
func (c *aboutCase) files(id string) {
	c.t.Helper()
	if code, body := c.asDan("create", `{"class": "Invoice", "id": "`+id+`", "values": {"number": "`+id+`", "supplier": "Paper Mill", "what": "Printer paper, 20 boxes", "total": "840.00 PLN"}}`); code != 200 {
		c.t.Fatalf("create %s: %d %s", id, code, body)
	}
	if code, body := c.asDan("transition", `{"class": "Invoice", "id": "`+id+`", "transition": "file"}`); code != 200 {
		c.t.Fatalf("file %s: %d %s", id, code, body)
	}
}

// read is a document as the server holds it, as far as the case reads it.
type read struct {
	ID             string                     `json:"id"`
	Title          string                     `json:"title"`
	State          string                     `json:"state"`
	CreatedBy      string                     `json:"created_by"`
	StateEnteredBy string                     `json:"state_entered_by"`
	Values         map[string]json.RawMessage `json:"values"`
}

func (r read) text(variable string) string {
	var s string
	json.Unmarshal(r.Values[variable], &s)
	return s
}

func (r read) turns() []map[string]string {
	var rows []map[string]string
	json.Unmarshal(r.Values["turns"], &rows)
	return rows
}

func (c *aboutCase) invoiceIs(id string) read {
	c.t.Helper()
	code, body := c.asDan("get", `{"class": "Invoice", "id": "`+id+`"}`)
	var got struct {
		Document read `json:"document"`
	}
	if err := json.Unmarshal([]byte(body), &got); code != 200 || err != nil {
		c.t.Fatalf("get %s: %d %s", id, code, body)
	}
	return got.Document
}

// errands are the pieces of work as a caller reads them.
func (c *aboutCase) errands(key string) []read {
	c.t.Helper()
	code, body := c.as(key, "query", `{"class": "Errand"}`)
	var got struct {
		Documents []read `json:"documents"`
	}
	if err := json.Unmarshal([]byte(body), &got); code != 200 || err != nil {
		c.t.Fatalf("the errands: %d %s", code, body)
	}
	return got.Documents
}

// until waits for what the case expects, and ends the test when it does
// not come.
func (c *aboutCase) until(what string, is func() bool) {
	c.t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for !is() {
		if time.Now().After(deadline) {
			_, errands := c.as(c.agentKey, "query", `{"class": "Errand"}`)
			_, invoices := c.asDan("query", `{"class": "Invoice"}`)
			c.t.Fatalf("it did not come to: %s\nthe errands: %s\nthe invoices: %s", what, errands, invoices)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// oneErrand waits for the one piece of work to rest, and answers it.
func (c *aboutCase) oneErrand(what string) read {
	c.t.Helper()
	var got read
	c.until(what, func() bool {
		all := c.errands(c.agentKey)
		if len(all) != 1 || all[0].State != "open" {
			return false
		}
		got = all[0]
		return true
	})
	return got
}

// The section of the chapter, played: Dan files an invoice, the runner
// makes a piece of work about it with the instruction of the state as
// its first turn, the model asks for two commands, the runner runs them
// as the agent, the invoice is released, and the work ends without the
// model being asked again.
func TestTheChapterOnWorkAboutADocument(t *testing.T) {
	chapter := runnerChapter(t)
	reply := longBlockOf(t, chapter, "the model codes the invoice")
	model := modelSaying(t, 100, 20, reply, "The model is asked a second time.")
	c := aboutAt(t, model, nil, nil)
	_, wrote, _ := c.running(agent.Options{Settings: c.aboutSettings(nil), Key: c.agentKey})
	c.files("FV-1")

	c.until("the invoice coded", func() bool { return c.invoiceIs("FV-1").State == "coded" })
	inv := c.invoiceIs("FV-1")
	if inv.StateEnteredBy != "ap-agent" || inv.text("cost_centre") != "410 Office" {
		t.Errorf("the invoice was coded by %q with the cost centre %q", inv.StateEnteredBy, inv.text("cost_centre"))
	}
	work := c.oneErrand("one piece of work, at rest")
	if work.CreatedBy != "ap-agent" || work.text("about") != "Invoice:FV-1" || work.Title != "Invoice:FV-1" || work.StateEnteredBy != "ap-agent" {
		t.Errorf("the piece of work: made by %q, about %q, titled %q, brought to rest by %q", work.CreatedBy, work.text("about"), work.Title, work.StateEnteredBy)
	}

	// The turns: the instruction, the model's words, and the results
	// with the row that ends the work.
	turns := work.turns()
	if len(turns) != 3 {
		t.Fatalf("the work has %d turns, want the instruction, the answer and the results:\n%v", len(turns), turns)
	}
	var first map[string]string
	if err := json.Unmarshal([]byte(blockOf(t, chapter, "the first turn")), &first); err != nil {
		t.Fatalf("the first turn of the chapter: %v", err)
	}
	if !reflect.DeepEqual(turns[0], first) {
		t.Errorf("the first turn is\n%v\nthe chapter shows\n%v", turns[0], first)
	}
	if turns[1]["who"] != "agent" || strings.TrimSpace(turns[1]["words"]) != strings.TrimSpace(reply) {
		t.Errorf("the second turn: %v", turns[1])
	}
	var results []json.RawMessage
	if err := json.Unmarshal([]byte(turns[2]["words"]), &results); err != nil || turns[2]["who"] != "results" || len(results) != 3 {
		t.Fatalf("the results: %v\n%v", err, turns[2])
	}
	for i, wants := range []string{`"command":"set","ok":true`, `"command":"transition","ok":true`} {
		if !strings.HasPrefix(string(results[i]), "{"+wants) {
			t.Errorf("result %d: %s", i+1, results[i])
		}
	}
	var last, shown any
	json.Unmarshal(results[2], &last)
	if err := json.Unmarshal([]byte(blockOf(t, chapter, "the row that ends the work")), &shown); err != nil {
		t.Fatalf("the row of the chapter: %v", err)
	}
	if !reflect.DeepEqual(last, shown) {
		t.Errorf("the row that ends the work is\n%s\nthe chapter shows\n%v", results[2], shown)
	}

	// The model was asked once, with the instruction as what it was
	// asked, and never again once the invoice had left the state.
	time.Sleep(1500 * time.Millisecond)
	bodies := model.heardBodies()
	if len(bodies) != 1 {
		t.Fatalf("the model was asked %d times, not once", len(bodies))
	}
	var asked struct {
		Messages []struct{ Role, Content string } `json:"messages"`
	}
	json.Unmarshal([]byte(bodies[0]), &asked)
	if len(asked.Messages) != 1 || asked.Messages[0].Role != "user" || asked.Messages[0].Content != first["words"] {
		t.Errorf("the request to the model:\n%s", bodies[0])
	}
	if got := c.errands(c.agentKey); len(got) != 1 {
		t.Errorf("%d pieces of work for one stay of the invoice", len(got))
	}
	if strings.Contains(bodies[0], c.agentKey) || strings.Contains(bodies[0], c.olgaKey) {
		t.Error("a key of the database went to the model")
	}

	// Who reads the work is its class's to say: finance does, Dan who
	// filed the invoice does not.
	if got := c.errands(c.annKey); len(got) != 1 {
		t.Errorf("Ann reads %d pieces of work", len(got))
	}
	if code, body := c.asDan("query", `{"class": "Errand"}`); code != 200 || !strings.Contains(body, `"documents":[]`) {
		t.Errorf("Dan reads the work: %d %s", code, body)
	}
	// Dan may not make one, with whatever he writes into it.
	if code, body := c.asDan("create", `{"class": "Errand", "values": {"about": "Invoice:FV-1"}}`); code != 403 {
		t.Errorf("Dan makes a piece of work: %d %s", code, body)
	}

	// The log of the invoice names the agent for what it did.
	_, events := c.asDan("events", `{"class": "Invoice", "id": "FV-1"}`)
	var ev struct {
		Events []struct {
			Kind, Name string
			ActorID    string `json:"actor_id"`
			ActorKind  string `json:"actor_kind"`
		} `json:"events"`
	}
	json.Unmarshal([]byte(events), &ev)
	var by []string
	for _, e := range ev.Events {
		by = append(by, strings.TrimSpace(e.Kind+" "+e.Name)+" by "+e.ActorID+" ("+e.ActorKind+")")
	}
	if want := []string{"created by dan (person)", "transition file by dan (person)", "set by ap-agent (agent)", "transition coded by ap-agent (agent)"}; !reflect.DeepEqual(by, want) {
		t.Errorf("the events of the invoice:\n%v\nwant\n%v", by, want)
	}

	// The runner's own log: the work it made, the claim, the commands and
	// the rest, and nothing of what was asked or answered.
	log := wrote.String()
	for _, part := range []string{`"document":"Invoice/FV-1","step":"make","ok":true`, `"step":"claim","ok":true`, `"command":"set","ok":true`, `"command":"transition","ok":true`, `"step":"rest","ok":true`} {
		if !strings.Contains(log, part) {
			t.Errorf("the runner's log has no %s:\n%s", part, log)
		}
	}
	for _, not := range []string{`"step":"go_on"`, "Printer paper", "410 Office", "Choose the cost centre"} {
		if strings.Contains(log, not) {
			t.Errorf("the runner's log holds %q:\n%s", not, log)
		}
	}
}

// One stay of a document in a state is one piece of work (ADR-0143,
// item 9): an agent that does not release leaves the invoice where it
// is, and neither the same runner, looking again, nor one started anew
// makes a second piece of work or asks the model again.
func TestWorkAboutADocument_OneStayOneWork(t *testing.T) {
	model := modelSaying(t, 10, 10, "I cannot tell from this.", "The model is asked for a second piece of work.")
	c := aboutAt(t, model, nil, nil)
	_, _, halt := c.running(agent.Options{Settings: c.aboutSettings(nil), Key: c.agentKey})
	c.files("FV-1")
	work := c.oneErrand("the work at rest, with the model's words")
	if turns := work.turns(); len(turns) != 2 || turns[1]["words"] != "I cannot tell from this." {
		t.Fatalf("the turns: %v", turns)
	}
	// The runner looks at every class again when it hears nothing.
	time.Sleep(2500 * time.Millisecond)
	halt()
	// A runner started anew knows nothing of what the first made.
	c.running(agent.Options{Settings: c.aboutSettings(nil), Key: c.agentKey})
	time.Sleep(2500 * time.Millisecond)
	if got := c.errands(c.agentKey); len(got) != 1 || got[0].ID != work.ID {
		t.Errorf("%d pieces of work for one stay of the invoice", len(got))
	}
	if n := len(model.heardBodies()); n != 1 {
		t.Errorf("the model was asked %d times for one stay", n)
	}
	if inv := c.invoiceIs("FV-1"); inv.State != "coding" {
		t.Errorf("the invoice is %s; nobody released it", inv.State)
	}

	// A second invoice is a second piece of work.
	c.files("FV-2")
	c.until("a second piece of work", func() bool { return len(c.errands(c.agentKey)) == 2 })
}

// A person takes the document over while the agent works (ADR-0143,
// item 11): the commands of the answer are judged by the class, which
// refuses them, and the work ends without the model being asked again.
func TestWorkAboutADocument_APersonTakesOver(t *testing.T) {
	chapter := runnerChapter(t)
	model := modelSaying(t, 10, 10, longBlockOf(t, chapter, "the model codes the invoice"), "The model is asked after the take over.")
	c := aboutAt(t, model, nil, nil)
	var once sync.Once
	// Ann takes the invoice over when the runner has claimed the work
	// and before it runs the answer's commands.
	takes := func(step, class, id string) error {
		if step == agent.StepClaimed && class == "Errand" {
			once.Do(func() {
				if code, body := c.as(c.annKey, "transition", `{"class": "Invoice", "id": "FV-1", "transition": "take_over"}`); code != 200 {
					t.Errorf("Ann takes over: %d %s", code, body)
				}
			})
		}
		return nil
	}
	c.running(agent.Options{Settings: c.aboutSettings(nil), Key: c.agentKey, Stop: takes})
	c.files("FV-1")
	work := c.oneErrand("the work at rest after the take over")
	turns := work.turns()
	if len(turns) != 3 {
		t.Fatalf("the turns: %v", turns)
	}
	results := turns[2]["words"]
	for _, part := range []string{`"command":"set","ok":false,"error":{"code":"forbidden"`, `"command":"transition","ok":false,"error":{"code":"not_run"`,
		`"code":"left_the_state","message":"the document Invoice FV-1 left the state coding and is in to_code_by_hand: the work on it ends here"`} {
		if !strings.Contains(results, part) {
			t.Errorf("the results have no %s:\n%s", part, results)
		}
	}
	if inv := c.invoiceIs("FV-1"); inv.State != "to_code_by_hand" || inv.StateEnteredBy != "ann" || inv.text("cost_centre") != "" {
		t.Errorf("the invoice: %s, entered by %q, cost centre %q", inv.State, inv.StateEnteredBy, inv.text("cost_centre"))
	}
	time.Sleep(1500 * time.Millisecond)
	if n := len(model.heardBodies()); n != 1 {
		t.Errorf("the model was asked %d times; after the take over nobody asks it again", n)
	}
}

// Where it writes is said once (ADR-0143, item 12; ADR-0130, item 9):
// without "writes": "anywhere" the runner makes the work, and answers
// the agent's write on a server that is no sandbox without running it.
// The work goes on, since the invoice is still in its state.
func TestWorkAboutADocument_WritesOnlyInASandbox(t *testing.T) {
	chapter := runnerChapter(t)
	model := modelSaying(t, 10, 10, longBlockOf(t, chapter, "the model codes the invoice"), "Then a person of finance has to do it.")
	c := aboutAt(t, model, nil, nil)
	set := c.aboutSettings(func(text string) string {
		if !strings.Contains(text, `"writes": "anywhere"`) {
			t.Fatal("the settings of the section do not let the runner write")
		}
		return strings.Replace(text, `,
      "writes": "anywhere"`, ``, 1)
	})
	c.running(agent.Options{Settings: set, Key: c.agentKey})
	c.files("FV-1")
	work := c.oneErrand("the work at rest")
	turns := work.turns()
	if len(turns) != 4 || !strings.Contains(turns[2]["words"], `"code":"not_a_sandbox"`) || strings.Contains(turns[2]["words"], "left_the_state") ||
		turns[3]["words"] != "Then a person of finance has to do it." {
		t.Errorf("the turns: %v", turns)
	}
	if inv := c.invoiceIs("FV-1"); inv.State != "coding" || inv.text("cost_centre") != "" {
		t.Errorf("the invoice: %s with the cost centre %q", inv.State, inv.text("cost_centre"))
	}
	if n := len(model.heardBodies()); n != 2 {
		t.Errorf("the model was asked %d times, not twice", n)
	}
}

// A state that is given its instruction while a document waits in it is
// found when the runner hears nothing for a whole wait and looks at
// every class; and a piece of work the database refuses to make is
// written to the runner's log and tried again by the same look.
func TestWorkAboutADocument_FoundByLookingAgain(t *testing.T) {
	chapter := runnerChapter(t)
	model := modelSaying(t, 10, 10, longBlockOf(t, chapter, "the model codes the invoice"))
	// The invoice has no word yet, and nobody may make a piece of work.
	c := aboutAt(t, model,
		func(class string) string {
			closed := strings.Replace(class, `"create": "USERKIND() = \"agent\""`, `"create": "FALSE"`, 1)
			if closed == class {
				t.Fatal("the class of the work does not say who makes one where the test closes it")
			}
			return closed
		},
		func(class string) string { return withoutTheWord(t, class) })
	_, wrote, _ := c.running(agent.Options{Settings: c.aboutSettings(nil), Key: c.agentKey})
	c.files("FV-1")
	time.Sleep(2500 * time.Millisecond)
	if log := wrote.String(); strings.Contains(log, `"step":"make"`) {
		t.Fatalf("the runner made work for a state with no instruction:\n%s", log)
	}

	// The state is given its instruction: the runner tries to make the
	// work, and the class of the work refuses it.
	c.olga("define_class", `{"definition": `+c.invoice+`}`)
	c.until("a refused making in the runner's log", func() bool {
		return strings.Contains(wrote.String(), `"document":"Invoice/FV-1","step":"make","ok":false,"code":"forbidden"`)
	})
	if got := c.errands(c.agentKey); len(got) != 0 {
		t.Fatalf("%d pieces of work, with nobody let to make one", len(got))
	}
	if inv := c.invoiceIs("FV-1"); inv.State != "coding" {
		t.Errorf("the invoice is %s", inv.State)
	}

	// The class of the work is mended: the next look makes it, and the
	// invoice is coded.
	c.olga("define_class", `{"definition": `+blockOf(t, chapter, "the errand about a document")+`}`)
	c.until("the invoice coded", func() bool { return c.invoiceIs("FV-1").State == "coded" })
	if got := c.oneErrand("one piece of work, at rest"); got.CreatedBy != "ap-agent" {
		t.Errorf("the work was made by %q", got.CreatedBy)
	}
}

// runningSlowly starts a runner whose one wait for changes lasts long,
// as a runner's does outside a test, and answers what it writes.
func (c *aboutCase) runningSlowly(o agent.Options, seconds int) *buffer {
	c.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	wrote := &buffer{}
	ready := make(chan string, 1)
	done := make(chan error, 1)
	o.Log, o.WaitSeconds = wrote, seconds
	o.Client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	o.Ready = func(address string) { ready <- address }
	go func() { done <- agent.Run(ctx, o) }()
	c.t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			c.t.Errorf("the runner ended with %v", err)
		}
	})
	select {
	case <-ready:
	case err := <-done:
		done <- err
		c.t.Fatalf("the runner ended before it worked: %v", err)
	case <-time.After(10 * time.Second):
		c.t.Fatal("the runner did not start")
	}
	return wrote
}

// The runner hears of a document that enters a state with an
// instruction, and makes its work then: it does not wait for the look at
// every class that comes when nothing was heard for a whole wait.
func TestWorkAboutADocument_MadeWhenTheDocumentEnters(t *testing.T) {
	chapter := runnerChapter(t)
	model := modelSaying(t, 10, 10, longBlockOf(t, chapter, "the model codes the invoice"))
	c := aboutAt(t, model, nil, nil)
	// One wait lasts 40 seconds: a runner that only looked when nothing
	// was heard would leave the invoice that long.
	wrote := c.runningSlowly(agent.Options{Settings: c.aboutSettings(nil), Key: c.agentKey}, 40)
	// It has looked at what waited before, and now waits for changes.
	time.Sleep(1500 * time.Millisecond)
	began := time.Now()
	c.files("FV-1")
	deadline := began.Add(15 * time.Second)
	for c.invoiceIs("FV-1").State != "coded" {
		if time.Now().After(deadline) {
			t.Fatalf("the invoice was not coded 15 seconds after it was filed; the runner wrote:\n%s", wrote.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	// A document that is made in a state with an instruction is heard of
	// too: a note begins in the state the agent reads it in.
	c.olga("define_class", `{"definition": {"name": "Note", "title": "text",
 "variables": {"text": {"type": "text"}},
 "states": {"initial": "reading", "list": ["reading", "read"], "final": ["read"],
   "agent": {"reading": {"instruction": "Read the note and take done."}}},
 "transitions": [{"name": "done", "from": "reading", "to": "read"}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "CREATEDBY() = USER()", "delete": "FALSE", "transition": {"done": "USER() = \"ap-agent\""}}}}`)
	began = time.Now()
	if code, body := c.asDan("create", `{"class": "Note", "id": "N-1", "values": {"text": "Paper Mill moved."}}`); code != 200 {
		t.Fatalf("create N-1: %d %s", code, body)
	}
	deadline = began.Add(15 * time.Second)
	for !strings.Contains(wrote.String(), `"document":"Note/N-1","step":"make","ok":true`) {
		if time.Now().After(deadline) {
			t.Fatalf("no work was made for a note made in a state with an instruction, 15 seconds after; the runner wrote:\n%s", wrote.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
}
