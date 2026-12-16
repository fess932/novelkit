package bqgrar

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/fess932/novelkit/markup"
	"github.com/fess932/novelkit/novel"
	"golang.org/x/net/html"
)

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}
func hasClass(n *html.Node, c string) bool {
	for _, v := range strings.Fields(attr(n, "class")) {
		if v == c {
			return true
		}
	}
	return false
}
func walk(n *html.Node, f func(*html.Node)) {
	f(n)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, f)
	}
}
func find(n *html.Node, f func(*html.Node) bool) *html.Node {
	if f(n) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if got := find(c, f); got != nil {
			return got
		}
	}
	return nil
}
func text(n *html.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	walk(n, func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
	})
	return strings.TrimSpace(b.String())
}
func inner(n *html.Node) string {
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		_ = html.Render(&b, c)
	}
	return b.String()
}
func remove(n *html.Node, pred func(*html.Node) bool) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if pred(c) {
			n.RemoveChild(c)
		} else {
			remove(c, pred)
		}
		c = next
	}
}
func parseBook(raw, id string) (*bookPage, error) {
	if bookURL(id) == "" {
		return nil, fmt.Errorf("bqgrar: invalid book ID %q: %w", id, novel.ErrBadReference)
	}
	doc, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		return nil, err
	}
	meta := map[string]string{}
	walk(doc, func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "meta" {
			meta[attr(n, "property")] = attr(n, "content")
		}
	})
	title := meta["og:novel:book_name"]
	if title == "" {
		title = meta["og:title"]
	}
	if title == "" {
		title = text(find(doc, func(n *html.Node) bool { return n.Data == "h1" }))
	}
	if title == "" {
		return nil, fmt.Errorf("bqgrar: book %s has no title", id)
	}
	p := &bookPage{book: novel.Book{ID: id, Title: title, Language: Language, URL: bookURL(id)}}
	a := meta["og:novel:author"]
	if a == "" {
		if n := find(doc, func(n *html.Node) bool {
			return n.Type == html.TextNode && authorLabel.MatchString(n.Data)
		}); n != nil {
			a = strings.TrimSpace(authorLabel.ReplaceAllString(n.Data, ""))
		}
	}
	if a != "" {
		p.book.Authors = []string{a}
	}
	if g := meta["og:novel:category"]; g != "" {
		p.book.Genres = []string{g}
	}
	base, _ := url.Parse(bookURL(id))
	cover := meta["og:image"]
	if cover == "" {
		// Hash-routed mirrors render no meta tags; the cover is the book box's image.
		if box := find(doc, func(n *html.Node) bool { return hasClass(n, "info") }); box != nil {
			if img := find(box, func(n *html.Node) bool { return n.Type == html.ElementNode && n.Data == "img" }); img != nil {
				cover = attr(img, "src")
			}
		}
	}
	if image, err := url.Parse(cover); err == nil && image.String() != "" {
		p.book.CoverURL = base.ResolveReference(image).String()
	}
	desc := find(doc, func(n *html.Node) bool { return hasClass(n, "intro") })
	if desc != nil {
		if dd := find(desc, func(n *html.Node) bool { return n.Data == "dd" }); dd != nil {
			desc = dd
		}
		remove(desc, func(n *html.Node) bool { return hasClass(n, "allshow") })
		p.book.Description = text(desc)
	} else {
		p.book.Description = meta["og:description"]
	}
	list := find(doc, func(n *html.Node) bool { return hasClass(n, "listmain") })
	if list == nil {
		return nil, fmt.Errorf("bqgrar: book %s has no chapter list", id)
	}
	seen := map[string]bool{}
	walk(list, func(n *html.Node) {
		if n.Type != html.ElementNode || n.Data != "a" {
			return
		}
		ref, err := url.Parse(attr(n, "href"))
		if err != nil {
			return
		}
		u := base.ResolveReference(ref)
		if u.Hostname() != base.Hostname() {
			return
		}
		have, prefix := u.Path, base.Path
		if base.Fragment != "" {
			have, prefix = u.Fragment, base.Fragment
		}
		chapter := strings.TrimPrefix(have, prefix)
		if chapter == have || !chapterID.MatchString(chapter) || seen[chapter] {
			return
		}
		seen[chapter] = true
		// Keep the Chinese heading intact. The generic chapter-number formatter
		// uses English punctuation; author notes have no chapter number at all.
		p.chapters = append(p.chapters, novel.ChapterInfo{ID: chapter, Index: len(p.chapters) + 1, Name: text(n)})
	})
	if len(p.chapters) == 0 {
		return nil, fmt.Errorf("bqgrar: book %s has an empty chapter list", id)
	}
	p.book.Editions = []novel.Edition{{Chapters: len(p.chapters)}}
	return p, nil
}

var authorLabel = regexp.MustCompile(`^\s*作\s*者\s*[：:]\s*`)
var paragraphBreak = regexp.MustCompile(`(?i)(?:<br\s*/?>\s*){2,}`)

func parseChapter(raw string) (string, error) {
	doc, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		return "", err
	}
	content := find(doc, func(n *html.Node) bool { return attr(n, "id") == "chaptercontent" })
	if content == nil {
		return "", fmt.Errorf("bqgrar: reader has no chapter text")
	}
	remove(content, func(n *html.Node) bool {
		if n.Type == html.TextNode {
			return strings.HasPrefix(strings.TrimSpace(n.Data), "请收藏本站：")
		}
		return hasClass(n, "readinline") || n.Data == "script" || n.Data == "style" || n.Data == "iframe" || n.Data == "noscript"
	})
	body := strings.TrimSpace(inner(content))
	// The reader uses double BRs for paragraphs. Real paragraph elements give
	// EPUB readers proper indentation and spacing, including CJK typography.
	if !strings.Contains(body, "<p") {
		var b strings.Builder
		for _, part := range paragraphBreak.Split(body, -1) {
			if part = strings.TrimSpace(part); part != "" {
				b.WriteString("<p>" + part + "</p>\n")
			}
		}
		body = b.String()
	}
	if strings.TrimSpace(markup.HTML(body).PlainText()) == "" {
		return "", fmt.Errorf("bqgrar: chapter is empty")
	}
	return body, nil
}
