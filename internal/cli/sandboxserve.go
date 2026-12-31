package cli

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/FadoDB/fadodb/fado"
	"github.com/FadoDB/fadodb/fado/httpdoor"
	"github.com/FadoDB/fadodb/fado/outbound"
	"github.com/FadoDB/fadodb/internal/server"
	"github.com/FadoDB/fadodb/internal/signon"
	"github.com/FadoDB/fadodb/internal/store"
)

// sandboxProgram is the command the server starts itself again with, for
// the program of one sandbox (ADR-0137). It is no command of a person:
// the server that starts it tells it everything over standard input, a
// JSON object a line, and it answers on standard output. It ends when
// its standard input does, so it never outlives the server.
const sandboxProgram = "serve-sandbox-of-server"

// sandboxSetup is the first line it is told: which sandbox it serves,
// where people reach it, how the server itself was set up, and the secret
// by which it knows a request of the server's own, another one each time
// it is started.
type sandboxSetup struct {
	Secret   string          `json:"secret"`
	Name     string          `json:"name"`
	File     string          `json:"file"`
	URL      string          `json:"url"`
	Pages    string          `json:"pages,omitempty"`
	Settings json.RawMessage `json:"settings,omitempty"`
}

// sandboxAsk is what it is asked after that, each with a number of its
// own, and sandboxAnswer what it answers; the answer with no number says
// where it serves, or why it does not.
type sandboxAsk struct {
	ID      int64                 `json:"id"`
	Do      string                `json:"do"`
	User    string                `json:"user,omitempty"`
	People  []store.SandboxMember `json:"people,omitempty"`
	Hash    string                `json:"hash,omitempty"`
	Origins []store.SandboxOrigin `json:"origins,omitempty"`
	// The answer to what it wanted itself, under the number it gave that.
	Held  *store.SandboxHeld `json:"held,omitempty"`
	File  string             `json:"file,omitempty"`
	Error *fado.Error        `json:"error,omitempty"`
}

type sandboxAnswer struct {
	ID      int64                `json:"id,omitempty"`
	Ready   string               `json:"ready,omitempty"`
	Ticket  string               `json:"ticket,omitempty"`
	Ends    int64                `json:"ends,omitempty"`
	Classes []store.RemovedClass `json:"classes,omitempty"`
	Held    *store.SandboxHeld   `json:"held,omitempty"`
	File    string               `json:"file,omitempty"`
	Error   *fado.Error          `json:"error,omitempty"`
	// Wants is no answer: the program asks its server something.
	Wants *sandboxWant `json:"wants,omitempty"`
}

// sandboxWant is what the program of a sandbox asks its server, with a
// number of its own: what the server holds, or one file it holds
// (ADR-0137, item 19).
type sandboxWant struct {
	ID   int64  `json:"id"`
	Do   string `json:"do"`
	Hash string `json:"hash,omitempty"`
}

// What it is asked to do: to take the people of the server as its own,
// to let one of them in once, to count its documents, to say what it
// holds, to hand over a file, and to remember what the server took from
// it. sandboxGiven is the server's answer to what the program wanted: what
// the server holds, or a file, by the same names.
const (
	sandboxPeople    = "people"
	sandboxTicket    = "ticket"
	sandboxDocuments = "documents"
	sandboxHeld      = "held"
	sandboxFile      = "file"
	sandboxTook      = "took"
	sandboxGiven     = "given"
)

// sendsNothing is the network of a sandbox: a definition is taken as the
// server takes it, since the hosts it names are checked, and a request
// is sent nowhere. The secrets of the server are not there either.
type sendsNothing struct{ fado.Outbound }

func (sendsNothing) Send(context.Context, *fado.OutboundRequest) (*fado.OutboundReply, error) {
	return nil, nothingSent()
}

func nothingSent() error {
	return &fado.Error{Code: store.CodeOutboundOff, Message: "this is a sandbox, and a sandbox sends nothing outside: the action was not sent",
		Hint: "what the action would send is shown by preview_action"}
}

// How the server says that a command is its own to hand on, and for whom
// (ADR-0137, item 13): the scheme of the header Authorization, with the
// secret it gave the program, and the header that names the caller.
const (
	serverScheme = "Fado-Server "
	serverCaller = "Fado-Caller"
)

// fromItsServer is who sends a request to a sandbox: whoever its server
// says, when the request proves to be the server's, and otherwise whoever
// the request itself proves to be.
func fromItsServer(secret string, side *store.SandboxSide, who httpdoor.Who) httpdoor.Who {
	return func(r *http.Request) (fado.Principal, error) {
		sent, ok := strings.CutPrefix(r.Header.Get("Authorization"), serverScheme)
		if !ok {
			return who(r)
		}
		var by store.SandboxCaller
		if secret == "" || subtle.ConstantTimeCompare([]byte(sent), []byte(secret)) != 1 || json.Unmarshal([]byte(r.Header.Get(serverCaller)), &by) != nil {
			return fado.Principal{}, store.ErrUnknownKey
		}
		return side.Caller(r.Context(), by)
	}
}

// runSandboxProgram serves one sandbox for the server that started it.
func runSandboxProgram(in io.Reader, out, stderr io.Writer) int {
	// An interrupt at a terminal, or of a service, reaches this program
	// too. The server ends it, once nothing of its own needs it.
	signal.Ignore(os.Interrupt, syscall.SIGTERM)
	answers := &oneAnswer{to: json.NewEncoder(out)}
	failed := func(err error) int {
		_ = answers.write(sandboxAnswer{Error: asRefusal(err)})
		return 1
	}
	lines := bufio.NewReader(in)
	first, err := lines.ReadBytes('\n')
	if err != nil {
		return failed(errors.New("it is started by a server, which tells it what to serve"))
	}
	var setup sandboxSetup
	if err := json.Unmarshal(first, &setup); err != nil {
		return failed(err)
	}
	told := &settings{}
	if len(setup.Settings) > 0 {
		if told, err = parseSettings(setup.Settings); err != nil {
			return failed(err)
		}
	}
	const name = "fadodb serve"
	above := &serverAbove{to: answers, files: passingOf(filepath.Dir(setup.File)), waits: map[int64]chan sandboxAsk{}, gone: make(chan struct{})}
	opened := fado.Options{Users: true, Alone: name, Server: above}
	if opened.Links, _, err = documentLinks(setup.Pages, setup.URL); err != nil {
		return failed(err)
	}
	if told.calls() {
		allowed, err := outbound.Allow(outbound.Options{Hosts: told.hosts, Connections: told.connections})
		if err != nil {
			return failed(err)
		}
		opened.Outbound = sendsNothing{allowed}
		opened.Secrets = func(context.Context, string, string) (string, error) { return "", nothingSent() }
	}
	db, err := fado.Open(setup.File, opened)
	if err != nil {
		return failed(err)
	}
	defer db.Close()
	side, ok := db.SandboxSide()
	if !ok {
		return failed(fmt.Errorf("%s is no sandbox", setup.File))
	}

	log := &requestLog{w: stderr}
	counted := newMetrics(version, time.Now())
	report := func(r httpdoor.Request) {
		log.write(r)
		counted.record(r)
	}
	var folder *server.Folder
	var home string
	if setup.Pages != "" {
		if folder, err = server.NewFolder(setup.Pages, report); err != nil {
			return failed(err)
		}
		defer folder.Close()
		if _, err := os.Stat(filepath.Join(setup.Pages, "index.html")); err == nil {
			home = "/"
		}
	}
	// The server in front passes every request on, and says who calls.
	loopback := []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")}
	pages, err := server.NewPages(db, server.PagesOptions{URL: setup.URL, Lengths: told.sessions, Report: report,
		Documents: signon.NewDocuments(documentOptions), Unused: told.grants, Proxies: loopback, Home: home})
	if err != nil {
		return failed(err)
	}
	who := fromItsServer(setup.Secret, side, pages.Who(httpdoor.Keys(db)))
	door, err := httpdoor.New(db, httpdoor.Options{Who: who, Limits: told.limits, Report: report,
		Agents: true, Version: version, Origin: pages.Origin, Page: conversationPage(setup.Pages), URL: setup.URL})
	if err != nil {
		return failed(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return failed(err)
	}
	srv := &http.Server{Handler: &served{db: db, door: door, pages: pages, folder: folder, path: setup.File, who: who, metrics: counted, report: report},
		ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	stopped := make(chan error, 1)
	go func() { stopped <- srv.Serve(ln) }()
	if err := answers.write(sandboxAnswer{Ready: ln.Addr().String()}); err != nil {
		return 1
	}

	ctx := context.Background()
	for {
		line, err := lines.ReadBytes('\n')
		if err != nil {
			break
		}
		var ask sandboxAsk
		if json.Unmarshal(line, &ask) != nil {
			continue
		}
		answer := sandboxAnswer{ID: ask.ID}
		switch ask.Do {
		case sandboxPeople:
			err = side.Members(ctx, ask.People)
		case sandboxTicket:
			answer.Ticket, answer.Ends, err = side.Ticket(ask.User)
		case sandboxDocuments:
			answer.Classes, err = side.Documents(ctx)
		case sandboxHeld:
			answer.Held, err = side.Held(ctx)
		case sandboxFile:
			answer.File, err = above.files.put("up", ask.ID, func() (io.ReadCloser, error) { return side.File(ctx, ask.Hash) })
		case sandboxTook:
			err = side.Took(ctx, ask.Origins)
		case sandboxGiven:
			above.given(ask)
			continue
		default:
			err = errors.New("the server asked " + ask.Do + ", which this program does not know")
		}
		if err != nil {
			answer.Error = asRefusal(err)
		}
		if err := answers.write(answer); err != nil {
			break
		}
	}
	close(above.gone)
	// The server closed the way it is told things: it ends as a server
	// does (ADR-0059, item 10).
	door.EndStreams()
	within, cancel := context.WithTimeout(ctx, stopWithin)
	defer cancel()
	if err := srv.Shutdown(within); err != nil {
		_ = srv.Close()
	}
	<-stopped
	if err := db.Close(); err != nil {
		fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	return 0
}

// asRefusal is an error as it goes over the pipe.
func asRefusal(err error) *fado.Error {
	e := new(fado.Error)
	if !errors.As(err, &e) {
		e = &fado.Error{Code: "storage", Message: err.Error()}
	}
	return e
}

// oneAnswer writes what the program says, a line at a time: its answers,
// and what the requests it serves want of the server meanwhile.
type oneAnswer struct {
	mu sync.Mutex
	to *json.Encoder
}

func (o *oneAnswer) write(a sandboxAnswer) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.to.Encode(a)
}

// serverAbove is how the program of a sandbox asks its server
// (store.ItsServer): a line that wants something, answered by a line
// that gives it.
type serverAbove struct {
	to    *oneAnswer
	files passing
	// gone is closed once the server says nothing more.
	gone chan struct{}

	mu    sync.Mutex
	last  int64
	waits map[int64]chan sandboxAsk
}

func (a *serverAbove) ask(ctx context.Context, w sandboxWant) (sandboxAsk, error) {
	to := make(chan sandboxAsk, 1)
	a.mu.Lock()
	a.last++
	w.ID = a.last
	a.waits[w.ID] = to
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.waits, w.ID)
		a.mu.Unlock()
	}()
	err := a.to.write(sandboxAnswer{Wants: &w})
	if err == nil {
		select {
		case given := <-to:
			if given.Error != nil {
				return sandboxAsk{}, given.Error
			}
			return given, nil
		case <-a.gone:
			err = errors.New("it is stopping")
		case <-ctx.Done():
			err = ctx.Err()
		}
	}
	return sandboxAsk{}, &fado.Error{Code: "storage", Message: "the server did not answer its sandbox: " + err.Error()}
}

// given hands what the server gave to whoever waits for it. A file
// nobody waits for any more is thrown away.
func (a *serverAbove) given(ask sandboxAsk) {
	a.mu.Lock()
	to := a.waits[ask.ID]
	delete(a.waits, ask.ID)
	a.mu.Unlock()
	switch {
	case to != nil:
		to <- ask
	case ask.File != "":
		a.files.drop(ask.File)
	}
}

func (a *serverAbove) Held(ctx context.Context) (*store.SandboxHeld, error) {
	given, err := a.ask(ctx, sandboxWant{Do: sandboxHeld})
	if err == nil && given.Held == nil {
		err = &fado.Error{Code: "storage", Message: "the server did not say what it holds"}
	}
	return given.Held, err
}

func (a *serverAbove) File(ctx context.Context, hash string) (io.ReadCloser, error) {
	given, err := a.ask(ctx, sandboxWant{Do: sandboxFile, Hash: hash})
	if err != nil {
		return nil, err
	}
	return a.files.take(given.File)
}

// passing is the folder in a sandbox's own through which a file goes from
// one of the two programs to the other: the one that gives writes it and
// says its name, and the one that takes reads it and throws it away. The
// server empties it before it starts the program.
type passing string

func passingOf(folder string) passing { return passing(filepath.Join(folder, "passing")) }

// put writes a file to be taken, and answers its name: by which way it
// goes, and the number of the question it answers.
func (p passing) put(way string, id int64, open func() (io.ReadCloser, error)) (string, error) {
	r, err := open()
	if err != nil {
		return "", err
	}
	defer r.Close()
	if err := os.MkdirAll(string(p), 0o700); err != nil {
		return "", err
	}
	name := way + "-" + strconv.FormatInt(id, 10)
	f, err := os.OpenFile(filepath.Join(string(p), name), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(f, r)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		p.drop(name)
		return "", err
	}
	return name, nil
}

// take opens a file that was put, which is gone once it is closed.
func (p passing) take(name string) (io.ReadCloser, error) {
	f, err := os.Open(filepath.Join(string(p), filepath.Base(name)))
	if err != nil {
		return nil, &fado.Error{Code: "storage", Message: "take a file from the other side: " + err.Error()}
	}
	return passed{f, func() { p.drop(name) }}, nil
}

func (p passing) drop(name string) { _ = os.Remove(filepath.Join(string(p), filepath.Base(name))) }

type passed struct {
	*os.File
	drop func()
}

func (f passed) Close() error {
	err := f.File.Close()
	f.drop()
	return err
}
