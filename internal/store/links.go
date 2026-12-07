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
	// Within is the address of a document within the program's own pages,
	// as people.html#/{app}/{class}/{id}: no scheme, no host and no slash
	// in front. No answer gives it. A message to a phone carries it when
	// the program gave no Document (ADR-0118, item 8): the device got its
	// subscription from one of those pages, and makes the address whole
	// from where it stands.
	Within string
	// WithinNoApp is to Within what NoApp is to Document.
	WithinNoApp string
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
// one that does not name the document. An address within the pages is
// refused when it is a whole address, or begins at the server's root.
func readLink(what, form string, within bool) (*linkForm, *Error) {
	bad := func(why string) *Error {
		hint := "write the address a document opens at, as https://acme.fadodb.app/people.html#/{app}/{class}/{id}"
		if within {
			hint = "write the address within the pages, as people.html#/{app}/{class}/{id}"
		}
		return hintf(CodeBadValue, "", "the address of "+what+" "+strings.TrimSpace(why)+": "+form, hint)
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
	if within {
		if err != nil || u.Scheme != "" || u.Host != "" || strings.HasPrefix(form, "/") || strings.TrimSpace(f.texts[0]) != f.texts[0] {
			return nil, bad("is no address within the pages")
		}
		return f, nil
	}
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
	return readPair(l.Document, l.NoApp, false)
}

// readWithin reads the forms of Options.Links within the pages; nil when
// there are none.
func readWithin(l DocumentLinks) (*links, *Error) {
	return readPair(l.Within, l.WithinNoApp, true)
}

// readPair reads the address of a document and that of a document of a
// class of no app, whole or within the pages.
func readPair(document, noApp string, within bool) (*links, *Error) {
	what, whatNoApp := "a document", "a document of a class of no app"
	if within {
		what, whatNoApp = "a document within the pages", "a document of a class of no app within the pages"
	}
	if document == "" {
		if noApp != "" {
			return nil, hintf(CodeBadValue, "", "the address of "+whatNoApp+" is given without the address of "+what, "give the address of "+what+" first")
		}
		return nil, nil
	}
	out := &links{}
	var e *Error
	if out.document, e = readLink(what, document, within); e != nil {
		return nil, e
	}
	if noApp != "" {
		if out.noApp, e = readLink(whatNoApp, noApp, within); e != nil {
			return nil, e
		}
		if out.noApp.has(holeApp) {
			return nil, hintf(CodeBadValue, "", "the address of "+whatNoApp+" names {app}: "+noApp, "leave {app} out of it")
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
	if _, e := readWithin(l); e != nil {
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
	return s.linkOf(s.links, class)
}

// DocumentWithin answers what makes the address of a document of the
// class within the program's own pages, nil when its documents have
// none: the program gave no Options.Links.Within, the class is not
// there, or it belongs to no app and the links say nothing of such a
// class. A message to a phone carries it (ADR-0118, item 8); no answer
// does.
func (s *Store) DocumentWithin(class string) func(id string) string {
	return s.linkOf(s.within, class)
}

// linkOf fills the app and the class into the form of the class, once;
// each id after.
func (s *Store) linkOf(l *links, class string) func(id string) string {
	if l == nil {
		return nil
	}
	s.cmu.RLock()
	c := s.classes[strings.ToUpper(class)]
	s.cmu.RUnlock()
	if c == nil {
		return nil
	}
	app, form := c.cls.App, l.document
	if app == "" {
		form = l.noApp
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
