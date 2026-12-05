package markup

import (
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/fess932/novelkit/novel"
)

// HTML is chapter content stored as markup.
//
// Unknown tags are unwrapped (their text survives), scripts and styles are
// dropped, unclosed tags are closed, and the site's own bookkeeping attributes
// are left behind.
type HTML string

// allowedTags maps the tags worth carrying into a book to what they become.
var allowedTags = map[string]string{
	"p": "p", "br": "br", "hr": "hr",
	"b": "strong", "strong": "strong",
	"i": "em", "em": "em",
	"u": "u", "s": "s", "strike": "s", "del": "del", "ins": "ins",
	"sup": "sup", "sub": "sub",
	"blockquote": "blockquote",
	"h1":         "h2", "h2": "h2", "h3": "h3", "h4": "h4", "h5": "h5", "h6": "h6",
	"ul": "ul", "ol": "ol", "li": "li",
	"a": "a", "img": "img",
	"code": "code", "pre": "pre",
	"table": "table", "thead": "thead", "tbody": "tbody",
	"tr": "tr", "td": "td", "th": "th",
	"figure": "figure", "figcaption": "figcaption",
}

// voidTags close themselves: XHTML wants <br/>, not <br>.
var voidTags = map[string]bool{"br": true, "hr": true, "img": true}

// dropTags are discarded along with their contents.
var dropTags = map[string]bool{
	"script": true, "style": true, "iframe": true, "noscript": true,
	"svg": true, "form": true, "button": true, "input": true, "head": true,
}

// blockTags separate paragraphs in PlainText.
var blockTags = map[string]bool{
	"p": true, "div": true, "li": true, "blockquote": true, "figcaption": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "tr": true,
}

func parseFragment(s string) []*html.Node {
	body := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(strings.NewReader(s), body)
	if err != nil {
		return nil
	}
	return nodes
}

// XHTML implements novel.Content.
func (h HTML) XHTML(images novel.ImageResolver) string {
	r := &htmlRenderer{images: images}
	var b strings.Builder
	for _, n := range parseFragment(string(h)) {
		r.node(&b, n)
	}
	return strings.TrimSpace(b.String())
}

// PlainText implements novel.Content.
func (h HTML) PlainText() string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			b.WriteString(n.Data)
		case html.ElementNode:
			name := strings.ToLower(n.Data)
			if dropTags[name] {
				return
			}
			if name == "br" {
				b.WriteString("\n")
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if n.Type == html.ElementNode && blockTags[strings.ToLower(n.Data)] {
			b.WriteString("\n\n")
		}
	}
	for _, n := range parseFragment(string(h)) {
		walk(n)
	}
	return collapse(b.String())
}

// leafBlocks hold text: their content is trimmed, and an empty paragraph is
// kept as a scene break, the same way ProseMirror paragraphs are written.
var leafBlocks = map[string]bool{
	"p": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"li": true, "td": true, "th": true, "figcaption": true,
}

// boxBlocks hold other blocks: each gets a line of its own.
var boxBlocks = map[string]bool{
	"blockquote": true, "ul": true, "ol": true, "figure": true,
	"table": true, "thead": true, "tbody": true, "tr": true,
}

type htmlRenderer struct {
	images novel.ImageResolver
	pre    int // inside <pre>: whitespace is content there
}

func (r *htmlRenderer) children(b *strings.Builder, n *html.Node) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		r.node(b, c)
	}
}

// inner renders a node's children on their own, trimmed of the spaces and line
// breaks sites leave at the edges of a block.
func (r *htmlRenderer) inner(n *html.Node) string {
	var b strings.Builder
	r.children(&b, n)
	return strings.Trim(b.String(), " ")
}

// squeeze turns every run of source whitespace — spaces, tabs, line breaks —
// into one space, as a browser would. A no-break space is content, not layout,
// so it stays.
func squeeze(s string) string {
	var b strings.Builder
	space := false
	for _, c := range s {
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' {
			space = true
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(c)
	}
	if space {
		b.WriteByte(' ')
	}
	return b.String()
}

func (r *htmlRenderer) node(b *strings.Builder, n *html.Node) {
	switch n.Type {
	case html.TextNode:
		if r.pre > 0 {
			b.WriteString(esc(n.Data))
			return
		}
		text := squeeze(n.Data)
		// At the start of a line — after a block, or at the very top — leading
		// whitespace is indentation, not text.
		if b.Len() == 0 || strings.HasSuffix(b.String(), "\n") {
			text = strings.TrimLeft(text, " ")
		}
		b.WriteString(esc(text))
		return
	case html.ElementNode:
		// handled below
	default:
		// Comments, doctype and the like have no place in a book.
		return
	}

	name := strings.ToLower(n.Data)
	if dropTags[name] {
		return
	}

	tag, ok := allowedTags[name]
	if !ok {
		r.children(b, n) // unknown wrapper: unwrap it
		return
	}

	switch tag {
	case "img":
		r.image(b, n)
		return
	case "a":
		href := attr(n, "href")
		if href == "" || !safeHref(href) {
			r.children(b, n) // link with no address: keep the text, drop the anchor
			return
		}
		b.WriteString(`<a href="` + esc(href) + `">`)
		r.children(b, n)
		b.WriteString("</a>")
		return
	}

	if voidTags[tag] {
		b.WriteString("<" + tag + "/>")
		if tag == "hr" {
			b.WriteString("\n")
		}
		return
	}

	switch {
	case tag == "pre":
		r.pre++
		b.WriteString("<pre>")
		r.children(b, n)
		b.WriteString("</pre>\n")
		r.pre--
		return
	case leafBlocks[tag]:
		blockStart(b)
		s := r.inner(n)
		if tag == "p" && s == "" {
			// An empty paragraph is a scene break on these sites, so keep it.
			b.WriteString("<p class=\"empty\"> </p>\n")
			return
		}
		b.WriteString("<" + tag + ">" + s + "</" + tag + ">\n")
		return
	case boxBlocks[tag]:
		blockStart(b)
		b.WriteString("<" + tag + ">\n" + strings.TrimSpace(r.inner(n)) + "\n</" + tag + ">\n")
		return
	}

	b.WriteString("<" + tag + ">")
	r.children(b, n)
	b.WriteString("</" + tag + ">")
}

// blockStart puts a block on a line of its own, dropping the space that
// whatever inline text came before it may have ended with.
func blockStart(b *strings.Builder) {
	s := b.String()
	if s == "" || strings.HasSuffix(s, "\n") {
		return
	}
	trimmed := strings.TrimRight(s, " ")
	b.Reset()
	b.WriteString(trimmed)
	if trimmed != "" {
		b.WriteString("\n")
	}
}

func (r *htmlRenderer) image(b *strings.Builder, n *html.Node) {
	src := attr(n, "src")
	if src == "" {
		src = attr(n, "data-src")
	}
	if src == "" {
		return
	}
	path, ok := resolve(r.images, novel.Image{URL: src, Ext: ExtOf(src)})
	if !ok {
		return
	}
	b.WriteString(`<div class="img"><img src="` + esc(path) + `" alt="` + esc(attr(n, "alt")) + `"/></div>` + "\n")
}

func attr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, name) {
			return a.Val
		}
	}
	return ""
}

// ExtOf extracts a file extension from an address.
func ExtOf(u string) string {
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		u = u[:i]
	}
	if i := strings.LastIndex(u, "."); i >= 0 && len(u)-i <= 6 {
		return strings.ToLower(u[i+1:])
	}
	return ""
}
