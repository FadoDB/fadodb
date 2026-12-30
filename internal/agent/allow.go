package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// The runner's address has two pages and no other (ADR-0130, item 6):
// one sends a person's browser to the server's page where they allow
// the runner, and one takes the code the server sends back.
const (
	pathAllow    = "/agent/allow"
	pathCallback = "/agent/callback"
)

// askedFor is how long a person has to allow the runner, once their
// browser was sent to the server: the server keeps its own request as
// long.
const askedFor = 15 * time.Minute

// asked is one request to be allowed that waits for its code.
type asked struct {
	verifier string
	back     string
	until    time.Time
}

// pages answers the runner's two pages.
func (r *runner) pages() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(pathAllow, r.allow)
	mux.HandleFunc(pathCallback, r.callback)
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
		if req.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			said(w, http.StatusMethodNotAllowed, "Not here", "This address only sends you to the server's page and takes you back.")
			return
		}
		mux.ServeHTTP(w, req)
	})
}

// allow sends the person's browser to the server's page, with the
// proof of this one request. A back address is kept when it is the
// server's own, so that the person ends where they came from.
func (r *runner) allow(w http.ResponseWriter, req *http.Request) {
	state, err := random()
	if err != nil {
		said(w, http.StatusInternalServerError, "Not now", "The runner could not start the request. Try again.")
		return
	}
	verifier, challenge, err := proof()
	if err != nil {
		said(w, http.StatusInternalServerError, "Not now", "The runner could not start the request. Try again.")
		return
	}
	back := req.URL.Query().Get("back")
	if !r.ours(back) {
		back = ""
	}
	r.mu.Lock()
	for s, a := range r.pending {
		if r.now().After(a.until) {
			delete(r.pending, s)
		}
	}
	r.pending[state] = asked{verifier: verifier, back: back, until: r.now().Add(askedFor)}
	r.mu.Unlock()
	http.Redirect(w, req, r.grant.page(state, challenge), http.StatusSeeOther)
}

// ours reports whether an address is one of the server the runner
// works at. Nobody is sent anywhere else.
func (r *runner) ours(address string) bool {
	if address == "" {
		return false
	}
	u, err := url.Parse(address)
	if err != nil || u.User != nil {
		return false
	}
	return u.Scheme+"://"+u.Host == r.set.Server
}

// callback takes the code the server sends back when the person
// allowed the runner, is given the passes for it, keeps them, and
// starts to work for that person.
func (r *runner) callback(w http.ResponseWriter, req *http.Request) {
	q := req.URL.Query()
	state := q.Get("state")
	r.mu.Lock()
	a, ok := r.pending[state]
	delete(r.pending, state)
	r.mu.Unlock()
	if !ok || state == "" || r.now().After(a.until) {
		said(w, http.StatusBadRequest, "Not allowed", "This request is not one the runner made, or it waited too long. Start again from where you were sent.")
		return
	}
	if iss := q.Get("iss"); iss != "" && iss != r.set.Server {
		said(w, http.StatusBadRequest, "Not allowed", "The answer did not come from the server the runner works at.")
		return
	}
	if q.Get("error") != "" {
		said(w, http.StatusOK, "Not allowed", "You did not allow the agent, so it does nothing for you.")
		return
	}
	code := q.Get("code")
	if code == "" {
		said(w, http.StatusBadRequest, "Not allowed", "The server sent no code.")
		return
	}
	got, err := r.grant.exchange(req.Context(), code, a.verifier)
	if err != nil {
		said(w, http.StatusBadGateway, "Not allowed", "The server gave the runner no pass. Start again from where you were sent.")
		return
	}
	// Who the pass acts for is asked of the server, never taken from
	// the request.
	access := got.Access
	d := &door{base: r.set.Server, web: r.web, agent: r.o.Agent, bearer: func(context.Context) (string, error) { return access, nil }}
	var who whoIs
	if err := r.read(req.Context(), d, "whoami", nil, &who); err != nil || who.For == "" || who.User.ID == "" {
		said(w, http.StatusBadGateway, "Not allowed", "The server did not say whom the pass is for.")
		return
	}
	one := pass{Person: who.For, Agent: who.User.ID, Access: got.Access, Renew: got.Renew, Expires: r.now().Add(time.Duration(got.ExpiresIn) * time.Second)}
	if err := r.kept.save(one); err != nil {
		said(w, http.StatusInternalServerError, "Not now", "The runner could not keep the pass.")
		return
	}
	r.log.line(entry{For: one.Person, Step: "allowed", OK: true})
	r.join(one)
	if a.back != "" {
		http.Redirect(w, req, a.back, http.StatusSeeOther)
		return
	}
	said(w, http.StatusOK, "Allowed", fmt.Sprintf("The agent now works for you, %s, as %s. It does what your groups let you do, until you end it on your account page at %s. You may close this page.", one.Person, one.Agent, r.set.Server))
}

// said writes one small page. It is built by hand: the program links
// no templates (ADR-0072).
func said(w http.ResponseWriter, status int, title, words string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, "<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\">"+
		"<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\"><title>"+html.EscapeString(title)+"</title>"+
		"<style>body{font:16px/1.5 system-ui,sans-serif;max-width:34rem;margin:4rem auto;padding:0 1rem}h1{font-size:1.25rem}</style>"+
		"</head><body><h1>"+html.EscapeString(title)+"</h1><p>"+html.EscapeString(words)+"</p></body></html>")
}

// journal writes the runner's own log: one JSON line for each claim
// and each command, and never an argument or an answer (ADR-0130,
// item 12).
type journal struct {
	mu  sync.Mutex
	out io.Writer
	now func() time.Time
}

// entry is one line of the log.
type entry struct {
	Time     string `json:"time"`
	For      string `json:"for,omitempty"`
	Document string `json:"document,omitempty"`
	Step     string `json:"step"`
	Command  string `json:"command,omitempty"`
	Sandbox  string `json:"sandbox,omitempty"`
	OK       bool   `json:"ok"`
	Code     string `json:"code,omitempty"`
	Ms       int64  `json:"ms"`
	// Words are the words of a failure to reach the server. They are
	// never the content of a document.
	Words string `json:"words,omitempty"`
}

func (j *journal) line(e entry) {
	if j == nil || j.out == nil {
		return
	}
	e.Time = j.now().UTC().Format("2006-01-02T15:04:05.000Z")
	text, err := json.Marshal(e)
	if err != nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	_, _ = j.out.Write(append(text, '\n'))
}
