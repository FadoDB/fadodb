package cli

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/FadoDB/fadodb/fado"
	"github.com/FadoDB/fadodb/internal/server"
	"github.com/FadoDB/fadodb/internal/store"
)

// The sandboxes a server makes of its own database (ADR-0137). Each has
// a folder of its own, an address of its own, and a program of its own:
// this one, started again as sandboxProgram (sandboxserve.go), which
// serves the one sandbox on this machine and is told what the server
// alone can tell it over its standard input. So a sandbox runs on what
// the server runs on, and nothing it does holds the server up. A program
// is started by the first request to its sandbox and ended when nobody
// asked it anything for sandboxIdle.

const (
	// sandboxStarts is how long a sandbox is given to answer once its
	// program is started: it opens its database, which it may have to
	// bring to the form of a newer engine first.
	sandboxStarts = 60 * time.Second
	// sandboxEnds is how long the program of a sandbox is given to end
	// what it runs, before it is stopped.
	sandboxEnds = stopWithin + 5*time.Second
	// sandboxGives is how long the server takes at most to answer what a
	// sandbox asks it.
	sandboxGives = 2 * time.Minute
)

// How long a sandbox runs with nobody asking it anything, and how often
// the server looks at those that run. A test makes both short.
var (
	sandboxIdle = 30 * time.Minute
	sandboxLook = 5 * time.Second
)

// sandboxHosts is how the sandboxes of a server are addressed: a scheme,
// and a host in which {name} stands for the name of one.
type sandboxHosts struct {
	scheme, before, after, port string
	// own is the name of the host of the server itself, which is never a
	// sandbox's.
	own string
}

// nameInHost is what stands for the name of a sandbox in its address.
const nameInHost = "{name}"

// newSandboxHosts reads the form of the addresses, and the address of
// the server itself, which may be empty.
func newSandboxHosts(form, own string) (*sandboxHosts, error) {
	if strings.Count(form, nameInHost) != 1 {
		return nil, errors.New("it has {name} once, where the name of the sandbox goes")
	}
	h := &sandboxHosts{}
	var rest string
	var ok bool
	if h.scheme, rest, ok = strings.Cut(form, "://"); !ok || h.scheme != "https" && h.scheme != "http" {
		return nil, errors.New("it begins with https:// or http://")
	}
	// What the address is once a name stands in it is what the pages of
	// a server take.
	if _, err := server.NewPages(nil, server.PagesOptions{URL: strings.Replace(form, nameInHost, "a", 1)}); err != nil {
		return nil, err
	}
	rest = strings.ToLower(strings.TrimSuffix(rest, "/"))
	h.before, h.after, _ = strings.Cut(rest, nameInHost)
	if strings.Contains(h.before, ":") {
		return nil, errors.New("{name} is part of the name of the host, and not of its port")
	}
	if i := strings.LastIndexByte(h.after, ':'); i >= 0 {
		h.after, h.port = h.after[:i], h.after[i:]
	}
	if !strings.HasPrefix(h.after, ".") && !strings.HasPrefix(h.after, "-") || !strings.Contains(h.after, ".") {
		return nil, errors.New("after {name} comes the rest of the host, as in https://{name}.fado.acme.example")
	}
	if u, err := url.Parse(own); err == nil {
		h.own = strings.ToLower(u.Hostname())
	}
	return h, nil
}

// address is where people open the sandbox of the name.
func (h *sandboxHosts) address(name string) string {
	return h.scheme + "://" + h.before + name + h.after + h.port
}

// name reads which sandbox a request is for, from the host it names; ""
// for a request to the server itself.
func (h *sandboxHosts) name(host string) string {
	if at, _, err := net.SplitHostPort(host); err == nil {
		host = at
	}
	host = strings.ToLower(host)
	if host == h.own || len(host) <= len(h.before)+len(h.after) || !strings.HasPrefix(host, h.before) || !strings.HasSuffix(host, h.after) {
		return ""
	}
	return host[len(h.before) : len(host)-len(h.after)]
}

// sandboxKeeper keeps the sandboxes of a server: the host program's part
// of them, as the database asks it (store.SandboxKeeper).
type sandboxKeeper struct {
	most   int
	of     string
	folder string
	setup  sandboxSetup
	stderr io.Writer
	front  *httputil.ReverseProxy
	// self is the program to start for a sandbox, with its arguments.
	self []string

	// changed and people are the database's, given when it is opened.
	changed func() int64
	people  func() []store.SandboxMember
	server  store.ItsServer

	// hosts is known once the server listens; ended says it stops.
	hosts atomic.Pointer[sandboxHosts]
	ended atomic.Bool
	done  chan struct{}

	mu    sync.Mutex
	boxes map[string]*sandboxBox
	// busy are the watch and the making of the first sandbox, which end
	// before the database is closed.
	busy sync.WaitGroup
}

// sandboxBox is one sandbox and the program that serves it, when one
// does. Its lock is held while a program is started or ended, so that
// two never open one database.
type sandboxBox struct {
	name string
	mu   sync.Mutex
	// runs changes under the lock only. Whoever only looks reads it
	// without: a box is often locked while its program runs.
	runs atomic.Pointer[sandboxRun]
	// told is the number of the people the program was last told of.
	told int64
	// inUse counts the requests under way, and used is when the last
	// one ended, in nanoseconds since the epoch.
	inUse atomic.Int64
	used  atomic.Int64
}

// newSandboxKeeper makes the keeper of the sandboxes of the database at
// the path. It makes nothing yet.
func newSandboxKeeper(path string, told *settings, pages string, stderr io.Writer) (*sandboxKeeper, error) {
	self, err := sandboxSelf()
	if err != nil {
		return nil, err
	}
	folder := told.sandboxes.folder
	if folder == "" {
		folder = strings.TrimSuffix(path, filepath.Ext(path)) + "-sandboxes"
	}
	if folder, err = filepath.Abs(folder); err != nil {
		return nil, err
	}
	if pages != "" {
		if pages, err = filepath.Abs(pages); err != nil {
			return nil, err
		}
	}
	k := &sandboxKeeper{most: told.sandboxes.most, of: sandboxName(path), folder: folder, self: self, stderr: stderr,
		setup: sandboxSetup{Settings: told.written, Pages: pages}, done: make(chan struct{}), boxes: map[string]*sandboxBox{}}
	k.front = &httputil.ReverseProxy{
		Transport: &http.Transport{MaxIdleConnsPerHost: 64, IdleConnTimeout: time.Minute, DisableCompression: true},
		// What a caller who left cut short is no line of the log.
		ErrorLog: log.New(io.Discard, "", 0),
		// A stream of changes is passed on as it comes.
		FlushInterval: -1,
		Rewrite: func(r *httputil.ProxyRequest) {
			to := r.In.Context().Value(sandboxRunKey{}).(*sandboxRun)
			r.Out.URL.Scheme, r.Out.URL.Host = "http", to.addr
			r.Out.Host = r.In.Host
			// Who calls is said once, by the server: whatever the caller
			// wrote of it is dropped with the header.
			r.Out.Header.Set("X-Forwarded-For", server.CallerAddress(r.In, told.proxies))
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() == nil {
				noSandbox(w, http.StatusBadGateway, "the sandbox did not answer; try again")
			}
		},
	}
	return k, nil
}

// sandboxRunKey is where a request carries the program it is for.
type sandboxRunKey struct{}

func (k *sandboxKeeper) Most() int  { return k.most }
func (k *sandboxKeeper) Of() string { return k.of }

func (k *sandboxKeeper) Address(name string) string {
	if h := k.hosts.Load(); h != nil {
		return h.address(name)
	}
	return ""
}

func (k *sandboxKeeper) People(changed func() int64, people func() []store.SandboxMember) {
	k.changed, k.people = changed, people
}

func (k *sandboxKeeper) Serves(server store.ItsServer) { k.server = server }

// at is the folder of a sandbox, and file its database.
func (k *sandboxKeeper) at(name string) string { return filepath.Join(k.folder, name) }
func (k *sandboxKeeper) file(name string) string {
	return filepath.Join(k.at(name), name+".fado")
}

// Make has the database of a sandbox made in a folder beside its place,
// which becomes its place when it is whole.
func (k *sandboxKeeper) Make(_ context.Context, name string, fill func(path string) error) error {
	if h := k.hosts.Load(); h != nil && h.own != "" {
		if u, err := url.Parse(h.address(name)); err == nil && u.Hostname() == h.own {
			return &fado.Error{Code: "bad_value", Path: "/name", Message: "a sandbox " + name + " would have the address of the server itself, " + h.address(name), Hint: "give it another name"}
		}
	}
	if _, err := os.Lstat(k.at(name)); err == nil {
		return &fado.Error{Code: "not_allowed", Message: "there are files at " + k.at(name) + " that the server did not make as a sandbox, and it touches none it does not know",
			Hint: "the operator of the server moves them away, or gives the sandbox another name"}
	}
	making := k.at(name) + ".making"
	// What an earlier making left when the server was stopped in it.
	if err := os.RemoveAll(making); err != nil {
		return cannotKeep(name, err)
	}
	if err := os.MkdirAll(making, 0o700); err != nil {
		return cannotKeep(name, err)
	}
	err := fill(filepath.Join(making, name+".fado"))
	if err == nil {
		if err = os.Rename(making, k.at(name)); err != nil {
			err = cannotKeep(name, err)
		}
	}
	if err != nil {
		_ = os.RemoveAll(making)
	}
	return err
}

func cannotKeep(name string, err error) error {
	return &fado.Error{Code: "storage", Message: "keep the files of the sandbox " + name + ": " + err.Error()}
}

func (k *sandboxKeeper) Look(name string) store.SandboxLook {
	look := store.SandboxLook{Asleep: true}
	if _, err := os.Stat(k.file(name)); err != nil {
		look.Missing = true
		return look
	}
	_ = filepath.WalkDir(k.at(name), func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				look.Size += info.Size()
			}
		}
		return nil
	})
	look.Asleep = !k.box(name).runs.Load().alive()
	return look
}

func (k *sandboxKeeper) Enter(ctx context.Context, name, person string) (*store.SandboxEntry, error) {
	run, done, err := k.wake(ctx, name)
	if err != nil {
		return nil, err
	}
	defer done()
	answer, err := run.ask(ctx, sandboxAsk{Do: sandboxTicket, User: person})
	if err != nil {
		return nil, err
	}
	return &store.SandboxEntry{URL: k.Address(name) + server.PageEnter + "?ticket=" + url.QueryEscape(answer.Ticket), Ends: answer.Ends}, nil
}

func (k *sandboxKeeper) Documents(ctx context.Context, name string) ([]store.RemovedClass, error) {
	run, done, err := k.wake(ctx, name)
	if err != nil {
		return nil, err
	}
	defer done()
	answer, err := run.ask(ctx, sandboxAsk{Do: sandboxDocuments})
	return answer.Classes, err
}

// Held, File and Took are what an import from a sandbox asks it
// (ADR-0137, items 16 to 18).
func (k *sandboxKeeper) Held(ctx context.Context, name string) (*store.SandboxHeld, error) {
	run, done, err := k.wake(ctx, name)
	if err != nil {
		return nil, err
	}
	defer done()
	answer, err := run.ask(ctx, sandboxAsk{Do: sandboxHeld})
	if err == nil && answer.Held == nil {
		err = &fado.Error{Code: "storage", Message: "the sandbox " + name + " did not say what it holds"}
	}
	return answer.Held, err
}

func (k *sandboxKeeper) File(ctx context.Context, name, hash string) (io.ReadCloser, error) {
	run, done, err := k.wake(ctx, name)
	if err != nil {
		return nil, err
	}
	defer done()
	answer, err := run.ask(ctx, sandboxAsk{Do: sandboxFile, Hash: hash})
	if err != nil {
		return nil, err
	}
	return run.files.take(answer.File)
}

func (k *sandboxKeeper) Took(ctx context.Context, name string, origins []store.SandboxOrigin) error {
	run, done, err := k.wake(ctx, name)
	if err != nil {
		return err
	}
	defer done()
	_, err = run.ask(ctx, sandboxAsk{Do: sandboxTook, Origins: origins})
	return err
}

// Send posts a command to the door of a sandbox, as one of the server's
// own to hand on (sandboxserve.go), and reads its answer.
func (k *sandboxKeeper) Send(ctx context.Context, name string, by store.SandboxCaller, command string, object []byte) ([]byte, error) {
	run, done, err := k.wake(ctx, name)
	if err != nil {
		return nil, err
	}
	defer done()
	caller, err := json.Marshal(by)
	if err != nil {
		return nil, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+run.addr+"/v1/"+command, bytes.NewReader(object))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", serverScheme+run.secret)
	r.Header.Set(serverCaller, string(caller))
	// What went wrong on the way is said by the server, whose caller may
	// have left or whose time for a command may be up.
	noAnswer := func(err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &fado.Error{Code: "storage", Message: "no answer came from the sandbox " + name + ": " + err.Error(),
			Hint: "the command may have been carried out there: read what it would have changed before sending it again"}
	}
	reply, err := k.front.Transport.RoundTrip(r)
	if err != nil {
		return nil, noAnswer(err)
	}
	defer reply.Body.Close()
	answer, err := io.ReadAll(reply.Body)
	if err != nil {
		return nil, noAnswer(err)
	}
	answer = bytes.TrimSpace(answer)
	switch reply.StatusCode {
	case http.StatusOK:
		return answer, nil
	case http.StatusUnauthorized:
		// The server proved itself, so it is the caller who is not let in.
		return nil, &fado.Error{Code: store.CodeForbidden, Path: "/sandbox", Message: "the sandbox " + name + " does not let " + by.ID + " in",
			Hint: "whoever was disabled there is enabled again there, with set_user"}
	}
	var said struct {
		Error *fado.Error `json:"error"`
	}
	if err := json.Unmarshal(answer, &said); err != nil || said.Error == nil {
		return nil, noAnswer(fmt.Errorf("it answered with the status %d and no refusal", reply.StatusCode))
	}
	return answer, said.Error
}

// Remove ends the program of a sandbox and takes its files away. Its
// place is free at once: the files are first moved out of it, so that
// one that is half gone is never served.
func (k *sandboxKeeper) Remove(_ context.Context, name string) error {
	b := k.box(name)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.runs.Swap(nil).end()
	going := k.at(name) + ".going"
	if err := os.RemoveAll(going); err != nil {
		return err
	}
	if err := os.Rename(k.at(name), going); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.RemoveAll(going)
}

// box answers the box of a sandbox, made at its first use.
func (k *sandboxKeeper) box(name string) *sandboxBox {
	k.mu.Lock()
	defer k.mu.Unlock()
	b := k.boxes[name]
	if b == nil {
		b = &sandboxBox{name: name}
		k.boxes[name] = b
	}
	return b
}

// there reports whether a sandbox of the name is or was served, or has
// its files: a name anybody may write in an address makes no box.
func (k *sandboxKeeper) there(name string) bool {
	k.mu.Lock()
	_, known := k.boxes[name]
	k.mu.Unlock()
	if known {
		return true
	}
	if !store.SandboxNamed(name) {
		return false
	}
	_, err := os.Stat(k.file(name))
	return err == nil
}

// wake answers the program of a sandbox, started if it does not run and
// told who the people of the server are if that changed. The caller
// calls done when it is through with it: until then it is not ended.
func (k *sandboxKeeper) wake(ctx context.Context, name string) (*sandboxRun, func(), error) {
	b := k.box(name)
	b.mu.Lock()
	defer b.mu.Unlock()
	if k.ended.Load() {
		return nil, nil, &fado.Error{Code: "closed", Message: "the server is stopping"}
	}
	if !b.runs.Load().alive() {
		if _, err := os.Stat(k.file(name)); err != nil {
			return nil, nil, &fado.Error{Code: store.CodeUnknownSandbox, Message: "the files of the sandbox " + name + " are not there"}
		}
		run, err := k.start(name)
		if err != nil {
			fmt.Fprintf(k.stderr, "%s the sandbox %s did not start: %v\n", sandboxLine, name, err)
			return nil, nil, &fado.Error{Code: "storage", Message: "the sandbox " + name + " did not start: " + err.Error()}
		}
		b.runs.Store(run)
		b.told = -1
	}
	if err := b.tell(ctx, k); err != nil {
		return nil, nil, err
	}
	b.inUse.Add(1)
	return b.runs.Load(), func() {
		b.used.Store(time.Now().UnixNano())
		b.inUse.Add(-1)
	}, nil
}

// tell gives the program the people of the server, when they changed
// since it was last told. The caller holds the lock of the box.
func (b *sandboxBox) tell(ctx context.Context, k *sandboxKeeper) error {
	// The number is read before the people: a change between the two is
	// told again, and never missed.
	now := k.changed()
	if now == b.told {
		return nil
	}
	// Somebody who gives up does not leave a sandbox with people who are
	// no longer the server's.
	if _, err := b.runs.Load().ask(context.WithoutCancel(ctx), sandboxAsk{Do: sandboxPeople, People: k.people()}); err != nil {
		return err
	}
	b.told = now
	return nil
}

// watch looks at the sandboxes that run until the server stops: it tells
// each of a change of the people, so that what somebody has open there
// ends when they leave the designers of the server, and ends one nobody
// used for sandboxIdle.
func (k *sandboxKeeper) watch() {
	tick := time.NewTicker(sandboxLook)
	defer tick.Stop()
	for {
		select {
		case <-k.done:
			return
		case <-tick.C:
		}
		k.mu.Lock()
		boxes := make([]*sandboxBox, 0, len(k.boxes))
		for _, b := range k.boxes {
			boxes = append(boxes, b)
		}
		k.mu.Unlock()
		for _, b := range boxes {
			// One being started, ended or told is left for the next look.
			if !b.mu.TryLock() {
				continue
			}
			if run := b.runs.Load(); run.alive() {
				if b.inUse.Load() == 0 && time.Since(time.Unix(0, b.used.Load())) >= sandboxIdle {
					run.end()
					b.runs.Store(nil)
				} else if err := b.tell(context.Background(), k); err != nil {
					fmt.Fprintf(k.stderr, "%s the sandbox %s was not told who the people of the server are: %v\n", sandboxLine, b.name, err)
				}
			}
			b.mu.Unlock()
		}
	}
}

// stop ends every sandbox that runs, all at the same time, and starts
// none after.
func (k *sandboxKeeper) stop() {
	if k.ended.Swap(true) {
		return
	}
	close(k.done)
	k.busy.Wait()
	k.mu.Lock()
	defer k.mu.Unlock()
	var all sync.WaitGroup
	for _, b := range k.boxes {
		all.Go(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.runs.Swap(nil).end()
		})
	}
	all.Wait()
	k.front.Transport.(*http.Transport).CloseIdleConnections()
}

// serve passes a request on to the sandbox it is for, and answers
// whether it was for one.
func (k *sandboxKeeper) serve(w http.ResponseWriter, r *http.Request) bool {
	h := k.hosts.Load()
	if h == nil {
		return false
	}
	name := h.name(r.Host)
	if name == "" {
		return false
	}
	if !k.there(name) {
		noSandbox(w, http.StatusNotFound, "there is no sandbox at this address")
		return true
	}
	run, done, err := k.wake(r.Context(), name)
	switch {
	case err == nil:
	case r.Context().Err() != nil:
		return true
	case fado.ErrorCode(err) == store.CodeUnknownSandbox:
		noSandbox(w, http.StatusNotFound, "there is no sandbox at this address")
		return true
	default:
		noSandbox(w, http.StatusServiceUnavailable, "the sandbox does not start; the log of its server says why")
		return true
	}
	defer done()
	k.pass(w, r, run)
	return true
}

// pass has the program of a sandbox answer a request. By itself Go's
// server throws away what is left of a request when its reply begins. A
// program that answers at once is then answered for while the end of the
// request is still being passed on to it: that fails, and with it goes the
// connection, in the middle of the reply. So both go on side by side.
func (k *sandboxKeeper) pass(w http.ResponseWriter, r *http.Request, run *sandboxRun) {
	// Over HTTP/2 they do so already, and it says that it cannot be asked.
	_ = http.NewResponseController(w).EnableFullDuplex()
	k.front.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sandboxRunKey{}, run)))
}

// noSandbox is what is said at the address of a sandbox that does not
// answer.
func noSandbox(w http.ResponseWriter, status int, what string) {
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, what+"\n")
}

// sandboxRun is the program of a sandbox while it runs.
type sandboxRun struct {
	addr string
	// secret is what it knows a request of the server's own by.
	secret string
	// server is what it may ask, and files where a file goes from one of
	// the two to the other.
	server store.ItsServer
	files  passing

	cmd  *exec.Cmd
	gone chan struct{}
	// in is written to under writes alone: whoever reads what the program
	// says never waits for the program to read.
	writes sync.Mutex
	in     io.WriteCloser

	mu    sync.Mutex
	last  int64
	waits map[int64]chan sandboxAnswer
}

func (r *sandboxRun) alive() bool {
	if r == nil {
		return false
	}
	select {
	case <-r.gone:
		return false
	default:
		return true
	}
}

// start starts the program of a sandbox and waits until it serves. The
// caller holds the lock of its box.
func (k *sandboxKeeper) start(name string) (*sandboxRun, error) {
	files := passingOf(k.at(name))
	// What was on its way when an earlier program ended.
	if err := os.RemoveAll(string(files)); err != nil {
		return nil, err
	}
	cmd := exec.Command(k.self[0], k.self[1:]...)
	cmd.Env = sandboxEnv(os.Environ())
	cmd.Dir = k.at(name)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = &sandboxLines{to: k.stderr, name: name}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	r := &sandboxRun{cmd: cmd, in: in, gone: make(chan struct{}), waits: map[int64]chan sandboxAnswer{}, secret: rand.Text(), server: k.server, files: files}
	first := make(chan sandboxAnswer, 1)
	go r.listen(out, first)
	setup := k.setup
	setup.File, setup.URL, setup.Name, setup.Secret = k.file(name), k.Address(name), name, r.secret
	if err := json.NewEncoder(in).Encode(setup); err != nil {
		r.end()
		return nil, fmt.Errorf("its program ended at once: %w", err)
	}
	late := time.NewTimer(sandboxStarts)
	defer late.Stop()
	select {
	case said := <-first:
		if said.Error != nil {
			r.end()
			return nil, said.Error
		}
		r.addr = said.Ready
		return r, nil
	case <-r.gone:
		return nil, errors.New("its program ended before it answered")
	case <-late.C:
		r.end()
		return nil, fmt.Errorf("its program did not answer within %s", sandboxStarts)
	}
}

// listen reads what the program answers until it ends: the first answer
// says that it serves, and every other is of a question.
func (r *sandboxRun) listen(out io.Reader, first chan<- sandboxAnswer) {
	lines := bufio.NewReader(out)
	for {
		line, err := lines.ReadBytes('\n')
		if err != nil {
			break
		}
		var said sandboxAnswer
		if json.Unmarshal(line, &said) != nil {
			continue
		}
		if said.Wants != nil {
			// What it wants may take a moment, and what it answers
			// meanwhile is read.
			go r.give(*said.Wants)
			continue
		}
		if said.ID == 0 {
			select {
			case first <- said:
			default:
			}
			continue
		}
		r.mu.Lock()
		to := r.waits[said.ID]
		delete(r.waits, said.ID)
		r.mu.Unlock()
		switch {
		case to != nil:
			to <- said
		case said.File != "":
			// Whoever asked for it gave up.
			r.files.drop(said.File)
		}
	}
	_ = r.cmd.Wait()
	close(r.gone)
}

// give answers what the program of a sandbox asks its server: what the
// server holds, or a file of it.
func (r *sandboxRun) give(want sandboxWant) {
	given := sandboxAsk{ID: want.ID, Do: sandboxGiven}
	ctx, cancel := context.WithTimeout(context.Background(), sandboxGives)
	defer cancel()
	var err error
	switch {
	case r.server == nil:
		err = errors.New("the server answers no sandbox yet")
	case want.Do == sandboxHeld:
		given.Held, err = r.server.Held(ctx)
	case want.Do == sandboxFile:
		given.File, err = r.files.put("down", want.ID, func() (io.ReadCloser, error) { return r.server.File(ctx, want.Hash) })
	default:
		err = errors.New("the sandbox asked " + want.Do + ", which its server does not know")
	}
	if err != nil {
		given.Error = asRefusal(err)
	}
	// A program that ended has nobody waiting.
	_ = r.tell(given)
}

// tell writes one line to the program.
func (r *sandboxRun) tell(q sandboxAsk) error {
	r.writes.Lock()
	defer r.writes.Unlock()
	return json.NewEncoder(r.in).Encode(q)
}

// ask sends the program a question and waits for its answer.
func (r *sandboxRun) ask(ctx context.Context, q sandboxAsk) (sandboxAnswer, error) {
	to := make(chan sandboxAnswer, 1)
	r.mu.Lock()
	r.last++
	q.ID = r.last
	r.waits[q.ID] = to
	r.mu.Unlock()
	err := r.tell(q)
	if err == nil {
		select {
		case said := <-to:
			if said.Error != nil {
				return sandboxAnswer{}, said.Error
			}
			return said, nil
		case <-r.gone:
			err = errors.New("its program ended")
		case <-ctx.Done():
			err = ctx.Err()
		}
	}
	r.mu.Lock()
	delete(r.waits, q.ID)
	r.mu.Unlock()
	return sandboxAnswer{}, &fado.Error{Code: "storage", Message: "the sandbox did not answer its server: " + err.Error()}
}

// end tells the program to end what it runs and waits until it has; one
// that does not is stopped.
func (r *sandboxRun) end() {
	if r == nil {
		return
	}
	_ = r.in.Close()
	late := time.NewTimer(sandboxEnds)
	defer late.Stop()
	select {
	case <-r.gone:
	case <-late.C:
		_ = r.cmd.Process.Kill()
		<-r.gone
	}
}

// sandboxSelf is this program, to be started again for a sandbox, with
// its first arguments. On Linux it is the one that runs, whatever stands
// at its path by now: a server whose program was replaced under it
// starts its sandboxes on what it runs on itself.
func sandboxSelf() ([]string, error) {
	if runtime.GOOS == "linux" {
		return []string{"/proc/self/exe", sandboxProgram}, nil
	}
	path, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("the program does not know its own file, which it starts for each sandbox: %w", err)
	}
	return []string{path, sandboxProgram}, nil
}

// sandboxEnv is what of the environment of the server the program of a
// sandbox gets: where it finds what it needs of the machine, and nothing
// else, since the secrets of the server may be there.
func sandboxEnv(all []string) []string {
	var out []string
	for _, v := range all {
		name, _, _ := strings.Cut(v, "=")
		switch strings.ToUpper(name) {
		case "HOME", "PATH", "TMPDIR", "TMP", "TEMP", "TZ", "ZONEINFO", "LANG", "LC_ALL", "SYSTEMROOT", "USERPROFILE",
			"GOMEMLIMIT", "GOMAXPROCS", "GOGC", "GODEBUG", "GOCOVERDIR", "SSL_CERT_FILE", "SSL_CERT_DIR":
			out = append(out, v)
		}
	}
	return out
}

// oneAtATime lets several write to one place, a line each: the server and
// the programs of its sandboxes.
type oneAtATime struct {
	mu sync.Mutex
	w  io.Writer
}

func (o *oneAtATime) Write(b []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.w.Write(b)
}

// serving tells the keeper where the server listens, from which the
// addresses of the sandboxes come when the settings name none, and
// begins its watch.
func (k *sandboxKeeper) serving(form, own, scheme, addr string) error {
	if form == "" {
		_, port, err := net.SplitHostPort(addr)
		if err != nil {
			return err
		}
		form = scheme + "://" + nameInHost + ".localhost:" + port
	}
	h, err := newSandboxHosts(form, own)
	if err != nil {
		return err
	}
	k.hosts.Store(h)
	k.busy.Go(k.watch)
	return nil
}

// first makes the sandbox every server has, when it is not there
// (ADR-0137, item 2), while the server answers already.
func (k *sandboxKeeper) first(ctx context.Context, db *fado.DB) {
	k.busy.Go(func() {
		all, err := db.Sandboxes(ctx, sandboxMaker)
		if err == nil {
			for _, i := range all.Sandboxes {
				if i.Default && !i.Missing {
					return
				}
			}
			var made *fado.SandboxInfo
			if made, err = db.MakeSandbox(ctx, store.DefaultSandbox, sandboxMaker); err == nil {
				fmt.Fprintf(k.stderr, "%s it made the sandbox %s of %s, at %s\n", sandboxLine, made.Name, k.of, made.URL)
				return
			}
		}
		if ctx.Err() == nil {
			fmt.Fprintf(k.stderr, "%s it did not make the sandbox %s: %v\n", sandboxLine, store.DefaultSandbox, err)
		}
	})
}

// sandboxMaker is the server itself, which makes the one sandbox nobody
// asked for.
var sandboxMaker = fado.As(fado.Principal{System: []string{fado.GroupAdministrators, fado.GroupDesigners}})

// sandboxLine begins a line of the server about its sandboxes.
const sandboxLine = "fadodb serve:"

// sandboxLines passes on what the program of a sandbox writes, a line at
// a time, each with the name of the sandbox: a line of the log of
// requests, which is JSON, gets it as a member.
type sandboxLines struct {
	to   io.Writer
	name string
	held []byte
}

func (l *sandboxLines) Write(b []byte) (int, error) {
	l.held = append(l.held, b...)
	for {
		i := strings.IndexByte(string(l.held), '\n')
		if i < 0 {
			return len(b), nil
		}
		line := string(l.held[:i+1])
		l.held = l.held[i+1:]
		if strings.HasPrefix(line, "{") {
			line = `{"sandbox":"` + l.name + `",` + line[1:]
		} else {
			line = "sandbox " + l.name + ": " + line
		}
		if _, err := io.WriteString(l.to, line); err != nil {
			return len(b), nil
		}
	}
}
