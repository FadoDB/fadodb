package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// The steps a test may stop the runner at, as the outbox is tested
// (ADR-0130, item 13).
const (
	StepHeard   = "heard"
	StepClaimed = "claimed"
	StepRan     = "ran"
)

// The signs a row of results may hold. The first is under the text
// limit a database is made with when it is told nothing; the others
// are tried when a database with a shorter limit refuses the row.
var resultSigns = []int{60000, 16000, 3000}

// Options are what a runner is started with.
type Options struct {
	// Settings say what it works.
	Settings Settings
	// Passes is the directory where it keeps the pass each person gave
	// it. It is needed for work for the creator.
	Passes string
	// Key is the runner's own key. It is needed for work as itself.
	Key string
	// Callback is where the server sends a person's browser back, when
	// it is not the address the runner listens at: a runner behind a
	// proxy is reached under the proxy's name.
	Callback string
	// Client sends the requests; http.DefaultClient when nil.
	Client *http.Client
	// Log is written one line for each claim and each command: when,
	// the document, the command, whether it was taken, how long. Never
	// an argument or an answer.
	Log io.Writer
	// Agent is what the runner calls itself to the server.
	Agent string
	// Ready is told where the runner listens, once it does.
	Ready func(address string)
	// Stop, when it answers an error, stops the work on a document at
	// that step, as a runner that died there would.
	Stop func(step, class, id string) error
	// Now is the clock; time.Now when nil.
	Now func() time.Time
	// WaitSeconds is how long one wait for changes lasts; 50 when 0.
	WaitSeconds int
}

// runner is a runner at work.
type runner struct {
	o     Options
	set   Settings
	web   *http.Client
	now   func() time.Time
	grant granter
	kept  *passes
	log   *journal

	mu      sync.Mutex
	ctx     context.Context
	people  map[string]context.CancelFunc
	pending map[string]asked
	wg      sync.WaitGroup
}

// attendant is the runner as one caller: a person's agent, or itself.
type attendant struct {
	// person is who it acts for; empty when it acts as itself.
	person string
	door   *door
	works  []Work
	holder *holder
}

// whoIs is what whoami answers, as far as the runner needs it.
type whoIs struct {
	User struct {
		ID string `json:"id"`
	} `json:"user"`
	For     string          `json:"for"`
	Sandbox json.RawMessage `json:"sandbox"`
}

func (w whoIs) sandbox() bool { return len(w.Sandbox) > 0 && string(w.Sandbox) != "null" }

// document is a document, as far as the runner needs it.
type document struct {
	Class     string                     `json:"class"`
	ID        string                     `json:"id"`
	State     string                     `json:"state"`
	Version   int64                      `json:"version"`
	CreatedBy string                     `json:"created_by"`
	Values    map[string]json.RawMessage `json:"values"`
}

// Run works what the settings name until ctx is done.
func Run(ctx context.Context, o Options) error {
	r := &runner{o: o, set: o.Settings, web: o.Client, now: o.Now, people: map[string]context.CancelFunc{}, pending: map[string]asked{}}
	if r.web == nil {
		r.web = http.DefaultClient
	}
	if r.now == nil {
		r.now = time.Now
	}
	if r.o.WaitSeconds <= 0 {
		r.o.WaitSeconds = 50
	}
	r.log = &journal{out: o.Log, now: r.now}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	r.ctx = ctx

	if r.set.works(ForNobody) {
		if strings.TrimSpace(o.Key) == "" {
			return fmt.Errorf("work for nobody needs the runner's own key: a user of the kind agent, and a key of it")
		}
	}
	address := ""
	var srv *http.Server
	if r.set.works(ForCreator) {
		kept, err := openPasses(o.Passes)
		if err != nil {
			return err
		}
		r.kept = kept
		ln, err := net.Listen("tcp", r.set.Listen)
		if err != nil {
			return fmt.Errorf("the runner cannot listen at %s: %w", r.set.Listen, err)
		}
		address = ln.Addr().String()
		redirect := o.Callback
		if redirect == "" {
			redirect = "http://" + address + pathCallback
		}
		r.grant = granter{base: r.set.Server, client: r.set.Client, redirect: redirect, web: r.web}
		srv = &http.Server{Handler: r.pages(), ReadHeaderTimeout: 10 * time.Second}
		r.wg.Add(1)
		go func() {
			defer r.wg.Done()
			_ = srv.Serve(ln)
		}()
		held, err := kept.all()
		if err != nil {
			return err
		}
		for _, one := range held {
			r.join(one)
		}
	}
	if r.set.works(ForNobody) {
		key := o.Key
		a := &attendant{works: r.set.workOf(ForNobody)}
		a.door = &door{base: r.set.Server, web: r.web, agent: o.Agent, bearer: func(context.Context) (string, error) { return key, nil }}
		r.wg.Add(1)
		go func() {
			defer r.wg.Done()
			r.attend(ctx, a)
		}()
	}
	if o.Ready != nil {
		o.Ready(address)
	}
	<-ctx.Done()
	if srv != nil {
		// The pages are closed first: the work waits for them to end.
		down, done := context.WithTimeout(context.Background(), 5*time.Second)
		_ = srv.Shutdown(down)
		done()
	}
	r.wg.Wait()
	return nil
}

// join starts the work for a person who gave a pass, in place of the
// work an earlier pass of theirs started.
func (r *runner) join(one pass) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if stop, ok := r.people[one.Person]; ok {
		stop()
	}
	ctx, stop := context.WithCancel(r.ctx)
	r.people[one.Person] = stop
	h := &holder{held: one, grant: r.grant, kept: r.kept, now: r.now, person: one.Person}
	h.onEnd = func(person string) {
		r.log.line(entry{For: person, Step: "ended", Code: "grant_ended"})
		stop()
	}
	a := &attendant{person: one.Person, works: r.set.workOf(ForCreator), holder: h}
	a.door = &door{base: r.set.Server, web: r.web, agent: r.o.Agent, bearer: h.bearer}
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		r.attend(ctx, a)
	}()
}

// attend works for one caller until ctx is done or the server takes
// its credential no more. Whatever else goes wrong, it starts again
// after a while: a server that is restarted finds its runner back.
func (r *runner) attend(ctx context.Context, a *attendant) {
	pause := time.Second
	for ctx.Err() == nil {
		began := r.now()
		err := r.session(ctx, a)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errNotLetIn) && a.holder != nil {
			a.holder.refused()
			return
		}
		code := "no_answer"
		if errors.Is(err, errNotLetIn) {
			code = "not_let_in"
		}
		r.log.line(entry{For: a.person, Step: "session", Code: code, Words: wordsOfError(err)})
		if r.now().Sub(began) > time.Minute {
			pause = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
		if pause < 30*time.Second {
			pause *= 2
		}
	}
}

// session learns who the runner is at the door and what the door
// offers, works what waited before, and then what it hears of.
func (r *runner) session(ctx context.Context, a *attendant) error {
	var who whoIs
	if err := r.read(ctx, a.door, "whoami", nil, &who); err != nil {
		return err
	}
	if a.person != "" && who.For != a.person {
		return fmt.Errorf("the pass kept for %s acts for %q", a.person, who.For)
	}
	tools, err := a.door.tools(ctx)
	if err != nil {
		return err
	}
	// Where the log stands is asked before what waits is read, so that
	// nothing that enters the state between the two is missed. A
	// document met twice is claimed once.
	_, after, err := r.changes(ctx, a, "", 0)
	if err != nil {
		return err
	}
	for _, w := range a.works {
		ids, err := r.waiting(ctx, a, w)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := r.work(ctx, a, w, who, tools, id); err != nil {
				return err
			}
		}
	}
	// Work about a document (ADR-0143): what waits for the caller in a
	// state with an instruction is given a piece of work, now and as the
	// runner hears of it.
	about, makes := a.aboutWork()
	made := newMade()
	if makes {
		if err := r.look(ctx, a, about, "", made); err != nil {
			return err
		}
	}
	for {
		events, next, err := r.changes(ctx, a, after, r.o.WaitSeconds)
		if err != nil {
			return err
		}
		var entered []string
		for _, e := range events {
			own := false
			for _, w := range a.works {
				if w.Class != e.Class {
					continue
				}
				own = true
				if w.State != e.ToState {
					continue
				}
				if err := r.work(ctx, a, w, who, tools, e.DocID); err != nil {
					return err
				}
			}
			if makes && !own && e.ToState != "" && !slices.Contains(entered, e.Class) {
				entered = append(entered, e.Class)
			}
		}
		if makes {
			// A document entered a state of another class: that class is
			// looked at. When nothing was heard for a whole wait, every
			// class is, which also finds a state that was given its
			// instruction meanwhile.
			if len(events) == 0 {
				entered = []string{""}
			}
			for _, class := range entered {
				if err := r.look(ctx, a, about, class, made); err != nil {
					return err
				}
			}
		}
		after = next
	}
}

// heard is one event of the stream of changes.
type heard struct {
	Class   string `json:"class"`
	DocID   string `json:"doc_id"`
	ToState string `json:"to_state"`
}

// changes asks for the transitions into the states the caller works,
// after a place in the log, and waits up to seconds for the first.
func (r *runner) changes(ctx context.Context, a *attendant, after string, seconds int) ([]heard, string, error) {
	classes, states := []string{}, []string{}
	seenClass, seenState := map[string]bool{}, map[string]bool{}
	for _, w := range a.works {
		if !seenClass[w.Class] {
			seenClass[w.Class] = true
			classes = append(classes, w.Class)
		}
		if !seenState[w.State] {
			seenState[w.State] = true
			states = append(states, w.State)
		}
	}
	args := map[string]any{"classes": classes, "kinds": []string{"transition"}, "to_states": states, "seconds": seconds}
	if _, makes := a.aboutWork(); makes {
		// Work about a document may be asked for by any class, in a
		// state the runner learns of from waiting: it hears of every
		// document made and every state entered.
		args = map[string]any{"kinds": []string{"created", "transition"}, "seconds": seconds}
	}
	if after != "" {
		args["after"] = after
	}
	var got struct {
		Events []heard `json:"events"`
		After  string  `json:"after"`
	}
	if err := r.read(ctx, a.door, "wait_for_changes", args, &got); err != nil {
		return nil, "", err
	}
	return got.Events, got.After, nil
}

// waiting lists the documents that stand in the state of a piece of
// work now.
func (r *runner) waiting(ctx context.Context, a *attendant, w Work) ([]string, error) {
	args := map[string]any{
		"class":  w.Class,
		"where":  `STATE() = "` + strings.ReplaceAll(w.State, `"`, `""`) + `"`,
		"fields": []string{},
		"limit":  1000,
	}
	var got struct {
		Documents []struct {
			ID string `json:"id"`
		} `json:"documents"`
	}
	if err := r.read(ctx, a.door, "query", args, &got); err != nil {
		var refused *refusedError
		if errors.As(err, &refused) {
			// A class the caller may not read, or one not there yet,
			// holds nothing for it.
			return nil, nil
		}
		return nil, err
	}
	ids := make([]string, 0, len(got.Documents))
	for _, d := range got.Documents {
		ids = append(ids, d.ID)
	}
	return ids, nil
}

// refusedError is a refusal of the database to a command the runner
// sent for itself.
type refusedError struct{ code, message string }

func (e *refusedError) Error() string { return e.code + ": " + e.message }

// read sends a command the runner needs for itself and reads its
// answer into out.
func (r *runner) read(ctx context.Context, d *door, command string, args any, out any) error {
	object := json.RawMessage("{}")
	if args != nil {
		text, err := json.Marshal(args)
		if err != nil {
			return err
		}
		object = text
	}
	text, refused, err := d.call(ctx, command, object)
	if err != nil {
		return err
	}
	if refused {
		code, message := refusalOf(text)
		return &refusedError{code: code, message: message}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal([]byte(text), out); err != nil {
		return fmt.Errorf("the answer of %s is not what the runner reads: %w", command, err)
	}
	return nil
}

// work takes one document that waits, runs what its words ask for,
// writes what happened and moves it on. An error it answers ends the
// session; a document it cannot work is left alone and nil answered.
func (r *runner) work(ctx context.Context, a *attendant, w Work, who whoIs, tools map[string]offered, id string) error {
	var read struct {
		Document document `json:"document"`
	}
	if err := r.read(ctx, a.door, "get", map[string]any{"class": w.Class, "id": id}, &read); err != nil {
		return r.unlessRefused(err)
	}
	doc := read.Document
	if doc.State != w.State {
		return nil
	}
	if a.person != "" && doc.CreatedBy != a.person {
		return nil
	}
	if r.stopped(StepHeard, w.Class, id) {
		return nil
	}
	began := r.now()
	claimed, code, err := r.move(ctx, a.door, w, id, w.Claim, doc.Version, nil)
	r.log.line(entry{For: a.person, Document: w.Class + "/" + id, Step: "claim", OK: code == "" && err == nil, Code: code, Ms: r.since(began)})
	if err != nil {
		return err
	}
	if code != "" {
		// Somebody else has it, or its person moved it meanwhile.
		return nil
	}
	if r.stopped(StepClaimed, w.Class, id) {
		return nil
	}

	var turns []row
	if text, ok := doc.Values[w.Turns]; ok && string(text) != "null" {
		if err := json.Unmarshal(text, &turns); err != nil {
			return fmt.Errorf("%s of %s %s is no rows of who and words: %w", w.Turns, w.Class, id, err)
		}
	}
	var words string
	if text, ok := doc.Values[w.Reads]; ok && string(text) != "null" {
		if err := json.Unmarshal(text, &words); err != nil {
			return fmt.Errorf("%s of %s %s is no text: %w", w.Reads, w.Class, id, err)
		}
	}
	steps := stepsSince(turns)
	turns = append(turns, row{Who: whoAgent, Words: words})
	blocks := Blocks(words)
	if len(blocks) == 0 {
		return r.write(ctx, a, w, id, w.Rest, claimed, turns, nil)
	}
	if steps >= w.MostSteps {
		results := []result{{Error: refusal(codeNoMore, fmt.Sprintf("the runner moved this document on %d times for one question, which is the most its settings allow: nothing of this answer was run", steps))}}
		return r.write(ctx, a, w, id, w.Rest, claimed, turns, results)
	}
	results := r.run(ctx, a, w, who, tools, doc, blocks)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if r.stopped(StepRan, w.Class, id) {
		return nil
	}
	// A piece of work about a document ends when the document has left
	// the state it was made for (ADR-0143, item 11): the results are
	// written with a row that says where it is, and the model is not
	// asked again.
	gone, where, err := r.left(ctx, a, w, doc, turns)
	if err != nil {
		return err
	}
	if gone {
		results = append(results, result{Error: refusal(codeLeft, where)})
		return r.write(ctx, a, w, id, w.Rest, claimed, turns, results)
	}
	return r.write(ctx, a, w, id, w.On, claimed, turns, results)
}

// run runs the blocks in their order and answers what each came to
// (ADR-0130, items 2, 8 and 9).
func (r *runner) run(ctx context.Context, a *attendant, w Work, who whoIs, tools map[string]offered, doc document, blocks []Block) []result {
	results := make([]result, 0, len(blocks))
	halted := false
	for place, b := range blocks {
		tool, known := tools[b.Command]
		sandbox := ""
		if tool.inSandbox {
			sandbox = sandboxOf(b.Args)
		}
		switch {
		case halted:
			results = append(results, result{Command: b.Command, Error: refusal(codeNotRun, "a command before it was refused, so this one was not run")})
			continue
		case b.Err != "":
			results = append(results, result{Command: b.Command, Error: refusal(codeBadBlock, b.Err)})
			halted = true
			continue
		case !known || !w.runs(b.Command):
			results = append(results, result{Command: b.Command, Error: refusal(codeNotOffered, "the door offers this caller no command "+b.Command+" for this work")})
			halted = true
			continue
		case !tool.reads && w.Writes != WritesAnywhere && !who.sandbox() && sandbox == "":
			says := "not run: " + b.Command + " writes, and this server is not a sandbox. By itself the agent writes only in a sandbox; here the person does it, or an operator allows it in the runner's settings"
			if tool.inSandbox {
				says += `. This server makes sandboxes: name one in args, as "sandbox": "sandbox", and the command is carried out there`
			}
			results = append(results, result{Command: b.Command, Error: refusal(codeNotASandbox, says)})
			halted = true
			continue
		}
		args := b.Args
		if tool.keyed {
			args = withKey(args, keyOf(doc.Class, doc.ID, doc.Version, place))
		}
		began := r.now()
		text, refused, err := a.door.call(ctx, b.Command, args)
		if err != nil && (tool.reads || tool.keyed) && ctx.Err() == nil && !isRPC(err) && !errors.Is(err, errNotLetIn) {
			// A command that reads, or one that takes a key, is safe to
			// send again when its answer did not arrive.
			text, refused, err = a.door.call(ctx, b.Command, args)
		}
		one := result{Command: b.Command}
		switch {
		case err == nil:
			one = answered(b.Command, text, refused)
		case isRPC(err):
			one.Error = refusal("refused", err.Error())
		default:
			one.Error = refusal(codeNoAnswer, "the answer of "+b.Command+" did not arrive, so whether it ran is unknown: read before you send it again")
		}
		code := ""
		if !one.OK {
			code, _ = refusalOf(`{"error":` + string(one.Error) + `}`)
			halted = true
		}
		r.log.line(entry{For: a.person, Document: doc.Class + "/" + doc.ID, Step: "command", Command: b.Command, Sandbox: sandbox, OK: one.OK, Code: code, Ms: r.since(began)})
		results = append(results, one)
	}
	return results
}

// write adds the rows of what happened to the turns and moves the
// document on, in one commit (ADR-0130, item 7). When the class's
// guard stops the transition that asks the model again, the document
// rests instead, and its results say why (item 10).
func (r *runner) write(ctx context.Context, a *attendant, w Work, id, transition string, claimed document, turns []row, results []result) error {
	for _, most := range resultSigns {
		rows := turns
		if results != nil {
			rows = append(append([]row{}, turns...), row{Who: whoResults, Words: wordsOf(results, most)})
		}
		began := r.now()
		_, code, err := r.move(ctx, a.door, w, id, transition, claimed.Version, map[string]any{w.Turns: rows})
		r.log.line(entry{For: a.person, Document: w.Class + "/" + id, Step: transition, OK: code == "" && err == nil, Code: code, Ms: r.since(began)})
		switch {
		case err != nil:
			return err
		case code == "":
			return nil
		case code == "guard_false" && transition != w.Rest:
			stopped := append(append([]result{}, results...), result{Error: refusal(codeNoMore, "the class does not let the work go on from here: its budget is reached, or another condition of the transition "+transition+" does not hold. The work rests until the person asks again")})
			return r.write(ctx, a, w, id, w.Rest, claimed, turns, stopped)
		case code == "stale_version" || code == "wrong_state" || code == "forbidden" || code == "guard_false":
			// The person moved the document, or the class lets the
			// runner do no more with it: it is let go (item 11).
			return nil
		}
		if results == nil {
			// Rows with no results cannot be made shorter.
			return nil
		}
		// Any other refusal is taken as rows the document cannot hold,
		// and shorter ones are tried.
	}
	return nil
}

// move takes a transition of a document with the version the runner
// read. It answers the document as it then stands, or the code of the
// database's refusal.
func (r *runner) move(ctx context.Context, d *door, w Work, id, transition string, version int64, values map[string]any) (document, string, error) {
	args := map[string]any{"class": w.Class, "id": id, "transition": transition, "version": version}
	if values != nil {
		args["values"] = values
	}
	var moved struct {
		Document document `json:"document"`
	}
	err := r.read(ctx, d, "transition", args, &moved)
	var refused *refusedError
	if errors.As(err, &refused) {
		return document{}, refused.code, nil
	}
	if err != nil {
		return document{}, "", err
	}
	return moved.Document, "", nil
}

// unlessRefused answers nil for a refusal of the database, which a
// session outlives, and the error otherwise.
func (r *runner) unlessRefused(err error) error {
	var refused *refusedError
	if errors.As(err, &refused) {
		return nil
	}
	return err
}

// stopped asks the test's hook whether the runner dies at this step.
func (r *runner) stopped(step, class, id string) bool {
	return r.o.Stop != nil && r.o.Stop(step, class, id) != nil
}

func (r *runner) since(began time.Time) int64 { return r.now().Sub(began).Milliseconds() }

// isRPC reports whether err is an error of the protocol: the door
// heard the request and did not take it, so the command did not run.
func isRPC(err error) bool {
	var e *rpcError
	return errors.As(err, &e)
}

// wordsOfError answers the words of an error, or none.
func wordsOfError(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
