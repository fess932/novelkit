// Package bqgrar reads Chinese novels from the bqg family of sites through a real Chrome.
// The site's chapter links redirect through JavaScript to its current reader;
// the browser follows those redirects and waits for the rendered chapter.
package bqgrar

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/fess932/novelkit/internal/browser"
	"github.com/fess932/novelkit/markup"
	"github.com/fess932/novelkit/novel"
)

const SourceID = "bqgrar"
const Language = "zh"
const DefaultSiteURL = "https://www.bqgrar.cc"

type Notice = browser.Notice
type Option func(*Source)

func WithThrottle(base, jitter time.Duration) Option {
	return func(s *Source) { s.br.BaseDelay, s.br.Jitter = base, jitter }
}
func WithRetries(n int) Option                { return func(s *Source) { s.br.Retries = n } }
func WithBrowser(path string) Option          { return func(s *Source) { s.br.Bin = path } }
func WithRemoteBrowser(address string) Option { return func(s *Source) { s.br.Remote = address } }
func WithVisibleBrowser(show bool) Option     { return func(s *Source) { s.br.Show = show } }
func WithPageTimeout(d time.Duration) Option  { return func(s *Source) { s.br.Timeout = d } }
func WithNotifier(fn func(Notice)) Option     { return func(s *Source) { s.br.Notify = fn } }

// Source owns one browser tab. Close it when done; a remote Chrome keeps running.
type Source struct {
	br    *browser.Browser
	mu    sync.Mutex
	books map[string]*bookPage
}

var _ novel.Source = (*Source)(nil)

func NewSource(opts ...Option) *Source {
	s := &Source{br: browser.New(), books: map[string]*bookPage{}}
	for _, o := range opts {
		o(s)
	}
	if s.br.Show && s.br.Timeout < 5*time.Minute {
		s.br.Timeout = 5 * time.Minute
	}
	return s
}
func (s *Source) Close() error             { return s.br.Close() }
func (s *Source) ID() string               { return SourceID }
func (s *Source) Supports(raw string) bool { _, ok := siteURL(raw); return ok }
func (s *Source) ParseRef(raw string) (string, bool) {
	u, ok := siteURL(raw)
	if !ok {
		return "", false
	}
	m := bookPath.FindStringSubmatch(u.Path)
	h := hashPath.FindStringSubmatch(u.Fragment)
	// Keep the origin in the identifier: different domains can reuse book IDs.
	u.RawPath, u.RawQuery, u.Fragment, u.RawFragment = "", "", "", ""
	u.ForceQuery = false
	switch {
	case m != nil && strings.TrimPrefix(strings.TrimPrefix(u.Host, "www."), "m.") == "bqgrar.cc":
		// The default site keeps the numeric ID that jobs and translations were stored under.
		return m[1], true
	case m != nil:
		u.Path = "/info/" + m[1] + "/"
	case h != nil && (u.Path == "" || u.Path == "/"):
		u.Path, u.Fragment = "/", "/book/"+h[1]+"/"
	default:
		return "", false
	}
	return u.String(), true
}

// Match a whole hostname, not a substring such as bqgrar.cc.example.org.
var siteHost = regexp.MustCompile(`^(?:(?:www|m)\.)?bqg[a-z0-9]*\.[a-z]{2,63}$`)
var bookPath = regexp.MustCompile(`^/info/([0-9]+)(?:/?|/[0-9]+(?:_[0-9]+)?\.html)$`)
var hashPath = regexp.MustCompile(`^/book/([0-9]+)(?:/?|/[0-9]+(?:_[0-9]+)?\.html)$`)
var numericID = regexp.MustCompile(`^[0-9]+$`)
var chapterID = regexp.MustCompile(`^[0-9]+(?:_[0-9]+)?\.html$`)

func siteURL(raw string) (*url.URL, bool) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, false
	}
	host := strings.ToLower(u.Hostname())
	u.Host = strings.ToLower(u.Host)
	return u, u.Port() == "" && siteHost.MatchString(host)
}

// Numeric identifiers are retained for jobs created before multi-domain support.
// New identifiers are canonical book URLs and survive a fresh Source on resume.
func bookURL(id string) string {
	if numericID.MatchString(id) {
		return DefaultSiteURL + "/info/" + id + "/"
	}
	u, ok := siteURL(id)
	if !ok || u.RawQuery != "" || u.ForceQuery || u.RawPath != "" {
		return ""
	}
	if u.Fragment != "" {
		h := hashPath.FindStringSubmatch(u.Fragment)
		if h == nil || u.Path != "/" || u.Fragment != "/book/"+h[1]+"/" {
			return ""
		}
		return u.String()
	}
	m := bookPath.FindStringSubmatch(u.Path)
	if m == nil || u.Path != "/info/"+m[1]+"/" {
		return ""
	}
	return u.String()
}

// A hash-routed mirror changes only the fragment between chapters, which would
// keep the old DOM; the query makes every chapter a document navigation.
func chapterURL(id, chapter string) string {
	b := bookURL(id)
	if base, page, ok := strings.Cut(b, "#"); ok {
		return base + "?" + chapter + "#" + page + chapter
	}
	return b + chapter
}
func (s *Source) Search(context.Context, string) ([]novel.Book, error) {
	return nil, novel.ErrUnsupported
}

type bookPage struct {
	book     novel.Book
	chapters []novel.ChapterInfo
}

func (s *Source) bookPage(ctx context.Context, id string) (*bookPage, error) {
	if bookURL(id) == "" {
		return nil, fmt.Errorf("bqgrar: invalid book ID %q: %w", id, novel.ErrBadReference)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.books[id]; p != nil {
		return p, nil
	}
	var html string
	if err := s.br.Visit(ctx, bookURL(id), `() => !!document.querySelector('.info h1') && !!document.querySelector('.listmain')`, `() => document.documentElement.outerHTML`, &html); err != nil {
		return nil, wrapError(err)
	}
	p, err := parseBook(html, id)
	if err != nil {
		return nil, err
	}
	s.books[id] = p
	return p, nil
}
func (s *Source) Book(ctx context.Context, id string) (*novel.Book, error) {
	p, err := s.bookPage(ctx, id)
	if err != nil {
		return nil, err
	}
	b := p.book
	b.Authors = append([]string(nil), b.Authors...)
	b.Genres = append([]string(nil), b.Genres...)
	b.Editions = append([]novel.Edition(nil), b.Editions...)
	return &b, nil
}
func (s *Source) Chapters(ctx context.Context, id, edition string) ([]novel.ChapterInfo, error) {
	p, err := s.bookPage(ctx, id)
	if err != nil {
		return nil, err
	}
	return append([]novel.ChapterInfo(nil), p.chapters...), nil
}

type rawChapter struct {
	Info novel.ChapterInfo `json:"info"`
	URL  string            `json:"url"`
	HTML string            `json:"html"`
}

func (s *Source) Chapter(ctx context.Context, id, edition string, ci novel.ChapterInfo) (*novel.Chapter, error) {
	if bookURL(id) == "" || !chapterID.MatchString(ci.ID) {
		return nil, fmt.Errorf("bqgrar: invalid chapter address %q/%q", id, ci.ID)
	}
	var page struct {
		HTML string `json:"html"`
		URL  string `json:"url"`
	}
	// Visiting the original URL forces a document navigation, even when the
	// reader's final destination uses a hash route. We never reuse an old DOM.
	ready := `() => { const c = document.querySelector('#chaptercontent'); return !!c && c.textContent.trim().length > 0 && !/^\s*(加载中|正在加载|Loading)/i.test(c.textContent); }`
	if err := s.br.Visit(ctx, chapterURL(id, ci.ID), ready, `() => ({html: document.documentElement.outerHTML, url: location.href})`, &page); err != nil {
		return nil, wrapError(err)
	}
	_, err := parseChapter(page.HTML)
	if err != nil {
		return nil, err
	}
	rc := rawChapter{Info: ci, URL: page.URL, HTML: page.HTML}
	raw, err := json.Marshal(rc)
	if err != nil {
		return nil, err
	}
	return rc.chapter(raw)
}
func (r rawChapter) chapter(raw []byte) (*novel.Chapter, error) {
	content, err := parseChapter(r.HTML)
	if err != nil {
		return nil, err
	}
	return &novel.Chapter{Info: r.Info, Content: markup.HTML(content), Raw: raw}, nil
}
func (s *Source) DecodeChapter(raw []byte) (*novel.Chapter, error) {
	var r rawChapter
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("bqgrar: chapter cache: %w", err)
	}
	if r.Info.ID == "" || strings.TrimSpace(markup.HTML(r.HTML).PlainText()) == "" {
		return nil, fmt.Errorf("bqgrar: empty chapter cache")
	}
	return r.chapter(raw)
}
func wrapError(err error) error {
	if errors.Is(err, browser.ErrNotFound) {
		return fmt.Errorf("bqgrar: %w: %w", novel.ErrNotFound, err)
	}
	return err
}

// Fetch keeps the browser's session for covers and illustrations.
func (s *Source) Fetch(ctx context.Context, raw string) ([]byte, string, error) {
	base, _ := url.Parse(DefaultSiteURL + "/")
	ref, err := url.Parse(raw)
	if err != nil {
		return nil, "", err
	}
	target := base.ResolveReference(ref)
	if target.Scheme != "https" && target.Scheme != "http" {
		return nil, "", fmt.Errorf("bqgrar: invalid image URL %q", raw)
	}
	// Covers are resolved against their book's domain by parseBook. Return to
	// that origin after a reader redirect, rather than the old default domain.
	if u, ok := siteURL(target.String()); ok {
		base = &url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/"}
	}
	// A cover may live on a CDN, while its request still needs the book site's
	// session. Book metadata is loaded again when resuming a job.
	s.mu.Lock()
	for _, p := range s.books {
		if p.book.CoverURL == target.String() {
			u, _ := url.Parse(p.book.URL)
			base = &url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/"}
			break
		}
	}
	s.mu.Unlock()
	if !s.br.OnSite(base.String()) {
		var ignored string
		if err := s.br.Visit(ctx, base.String(), `() => !!document.body`, `() => ''`, &ignored); err != nil {
			return nil, "", err
		}
	}
	var got struct {
		Status int    `json:"status"`
		Type   string `json:"type"`
		Data   string `json:"data"`
	}
	if err := s.br.Eval(ctx, "image "+target.String(), jsFetch, &got, target.String()); err != nil {
		return nil, "", err
	}
	if got.Status == 404 {
		return nil, "", novel.ErrNotFound
	}
	if got.Status != 200 {
		return nil, "", fmt.Errorf("bqgrar: image %s: HTTP %d", target, got.Status)
	}
	data, err := base64.StdEncoding.DecodeString(got.Data)
	return data, got.Type, err
}

const jsFetch = `async (url) => {
 const r = await fetch(url, {credentials:'include'});
 if (!r.ok) return {status:r.status};
 const blob = await r.blob();
 const data = await new Promise((resolve,reject) => { const f=new FileReader(); f.onload=()=>resolve(String(f.result).replace(/^data:[^,]*,/,'')); f.onerror=()=>reject(f.error); f.readAsDataURL(blob); });
 return {status:r.status,type:blob.type,data};
}`
