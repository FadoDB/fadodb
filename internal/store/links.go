package store

import (
	"net/url"
	"strings"
)

// A document carries its link (ADR-0111): when the program that opens the
// database says where a document opens for people, every answer that
// holds a document gives the address it opens at, which a person follows
// and an agent hands on. The engine knows no page of its own: the program
// tells it the form of the address, and the engine fills in the app, the
// class and the id.

// DocumentLinks says where a document opens for people. Each address is
// absolute, http or https, and names the document by {id}; {class} and
// {app} stand for its class and the app the class belongs to. What is
// filled in is escaped as a part of a path is, so that an id such as
// FV/2026/11/0043 stays one part: FV%2F2026%2F11%2F0043.
type DocumentLinks struct {
	// Document is the address of a document.
	Document string
	// NoApp is the address of a document of a class that belongs to no
	// app. Left out, a class of no app takes Document when Document names
	// no {app}, and its documents have no link when it does.
	NoApp string
}

// linkForm is an address with its holes: the text before each hole, the
// hole, and the text after the last.
type linkForm struct {
	texts []string
	holes []string
}

// The holes an address may have.
const (
	holeApp   = "app"
	holeClass = "class"
	holeID    = "id"
)

// readLink reads the form of an address, and refuses one that is no
// absolute http or https address, one with a hole of another name, and
// one that does not name the document.
func readLink(what, form string) (*linkForm, *Error) {
	bad := func(why string) *Error {
		return hintf(CodeBadValue, "", "the address of "+what+" "+strings.TrimSpace(why)+": "+form,
			"write the address a document opens at, as https://acme.fadodb.app/people.html#/{app}/{class}/{id}")
	}
	f := &linkForm{}
	rest := form
	for {
		open := strings.IndexByte(rest, '{')
		if open < 0 {
			f.texts = append(f.texts, rest)
			break
		}
		shut := strings.IndexByte(rest[open:], '}')
		if shut < 0 {
			return nil, bad("opens a hole it does not close")
		}
		hole := rest[open+1 : open+shut]
		switch hole {
		case holeApp, holeClass, holeID:
		default:
			return nil, bad("has the hole {" + hole + "}, and the holes are {app}, {class} and {id}")
		}
		f.texts = append(f.texts, rest[:open])
		f.holes = append(f.holes, hole)
		rest = rest[open+shut+1:]
	}
	if !f.has(holeID) {
		return nil, bad("does not name the document by {id}")
	}
	u, err := url.Parse(f.fill("a", "a", "a"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, bad("is no absolute http or https address")
	}
	return f, nil
}

// has says whether the form has a hole of the name.
func (f *linkForm) has(hole string) bool {
	for _, h := range f.holes {
		if h == hole {
			return true
		}
	}
	return false
}

// fill makes the address of one document.
func (f *linkForm) fill(app, class, id string) string {
	var b strings.Builder
	for i, h := range f.holes {
		b.WriteString(f.texts[i])
		switch h {
		case holeApp:
			b.WriteString(url.PathEscape(app))
		case holeClass:
			b.WriteString(url.PathEscape(class))
		case holeID:
			b.WriteString(url.PathEscape(id))
		}
	}
	b.WriteString(f.texts[len(f.texts)-1])
	return b.String()
}

// links are the forms the program gave, read.
type links struct {
	document, noApp *linkForm
}

// readLinks reads the forms of Options.Links; nil when there are none.
func readLinks(l DocumentLinks) (*links, *Error) {
	if l.Document == "" {
		if l.NoApp != "" {
			return nil, hintf(CodeBadValue, "", "the address of a document of a class of no app is given without the address of a document", "give the address of a document first")
		}
		return nil, nil
	}
	out := &links{}
	var e *Error
	if out.document, e = readLink("a document", l.Document); e != nil {
		return nil, e
	}
	if l.NoApp != "" {
		if out.noApp, e = readLink("a document of a class of no app", l.NoApp); e != nil {
			return nil, e
		}
		if out.noApp.has(holeApp) {
			return nil, hintf(CodeBadValue, "", "the address of a document of a class of no app names {app}: "+l.NoApp, "leave {app} out of it")
		}
	} else if !out.document.has(holeApp) {
		out.noApp = out.document
	}
	return out, nil
}

// CheckLinks says what is wrong with the addresses, nil when nothing is:
// what Open refuses them for, asked before (ADR-0111).
func CheckLinks(l DocumentLinks) error {
	if _, e := readLinks(l); e != nil {
		return e
	}
	return nil
}

// DocumentLink answers what makes the link of a document of the class from
// its id, nil when its documents have none: the program gave no
// Options.Links, the class is not there, or it belongs to no app and the
// links say nothing of such a class. The app and the class are filled in
// once, here; each id after.
func (s *Store) DocumentLink(class string) func(id string) string {
	if s.links == nil {
		return nil
	}
	s.cmu.RLock()
	c := s.classes[strings.ToUpper(class)]
	s.cmu.RUnlock()
	if c == nil {
		return nil
	}
	app, form := c.cls.App, s.links.document
	if app == "" {
		form = s.links.noApp
	}
	if form == nil {
		return nil
	}
	only := form.partial(app, c.cls.Name)
	return only.fillID
}

// fillID makes the address of one document from a form whose only holes
// are its id, in one allocation: an id that needs no escaping is not
// copied first.
func (f *linkForm) fillID(id string) string {
	id = url.PathEscape(id)
	n := len(id) * len(f.holes)
	for _, t := range f.texts {
		n += len(t)
	}
	var b strings.Builder
	b.Grow(n)
	for i := range f.holes {
		b.WriteString(f.texts[i])
		b.WriteString(id)
	}
	b.WriteString(f.texts[len(f.texts)-1])
	return b.String()
}

// partial is the form with the app and the class filled in, and the id
// left a hole.
func (f *linkForm) partial(app, class string) *linkForm {
	out := &linkForm{}
	text := f.texts[0]
	for i, h := range f.holes {
		switch h {
		case holeApp:
			text += url.PathEscape(app)
		case holeClass:
			text += url.PathEscape(class)
		default:
			out.texts = append(out.texts, text)
			out.holes = append(out.holes, h)
			text = ""
		}
		text += f.texts[i+1]
	}
	out.texts = append(out.texts, text)
	return out
}
