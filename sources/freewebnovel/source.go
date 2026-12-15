// Package freewebnovel plugs freewebnovel.com into novelkit: an English-language
// site of web novels and translations of Chinese and Korean ones.
//
// The site does not work without JavaScript — the chapter list is paged by a
// script and a chapter's paragraphs may be served shuffled, then put back in
// order in the browser — so this source drives a real Chrome (headless by
// default) and reads the pages only after their scripts have run. An installed
// Chrome or Edge is used; failing that, Chromium is downloaded once.
//
//	src := freewebnovel.NewSource()
//	defer src.Close()
package freewebnovel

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

	"github.com/fess932/novelkit/markup"
	"github.com/fess932/novelkit/novel"
)

// SourceID is written into the job cache, so it must stay stable.
const SourceID = "freewebnovel"

// Language is what the site serves: everything on it is in English, whatever
// language the novel was first written in.
const Language = "en"

// DefaultSiteURL is the site's address.
const DefaultSiteURL = "https://freewebnovel.com"

// Notice tells the caller that the source is waiting or retrying. Worth showing
// to a user, so a long pause does not look like a hang.
type Notice struct {
	Kind    string // "retry", "challenge", "browser"
	Message string
	Wait    time.Duration
	Attempt int
}

// Option configures a source.
type Option func(*Source)

// WithThrottle sets the pause between page loads: base plus a random addition up to jitter.
func WithThrottle(base, jitter time.Duration) Option {
	return func(s *Source) { s.br.baseDelay, s.br.jitter = base, jitter }
}

// WithRetries sets how many times a failed page load is retried.
func WithRetries(n int) Option { return func(s *Source) { s.br.retries = n } }

// WithBrowser points at the Chrome (or Chromium, or Edge) executable to drive.
// Empty means look for an installed one, and download Chromium if there is none.
func WithBrowser(path string) Option { return func(s *Source) { s.br.bin = path } }

// WithRemoteBrowser drives a Chrome that is already running elsewhere, such as
// a headless-shell container, instead of starting one: url is its DevTools
// address, http://chrome:9222 or ws://.... The source opens one tab in it and
// closes only that tab when done, and reconnects if that browser restarts.
func WithRemoteBrowser(url string) Option { return func(s *Source) { s.br.remote = url } }

// WithVisibleBrowser opens a real window instead of running headless. Useful
// when Cloudflare will not let a headless browser through: the check can then
// be passed by hand and the download carries on.
func WithVisibleBrowser(show bool) Option { return func(s *Source) { s.br.show = show } }

// WithPageTimeout caps how long a single page may take to become readable,
// a Cloudflare check included.
func WithPageTimeout(d time.Duration) Option { return func(s *Source) { s.br.timeout = d } }

// WithSiteURL is for mirrors.
func WithSiteURL(u string) Option {
	return func(s *Source) { s.site = strings.TrimRight(u, "/") }
}

// WithNotifier subscribes the caller to wait and retry notices.
func WithNotifier(fn func(Notice)) Option { return func(s *Source) { s.br.notify = fn } }

// Source implements novel.Source for freewebnovel.com.
//
// It owns a browser: call Close when done with it.
type Source struct {
	site string
	br   *browser

	mu    sync.Mutex
	books map[string]*bookPage // the book page, read once per run
}

// NewSource creates a source. The browser is started on first use.
func NewSource(opts ...Option) *Source {
	s := &Source{
		site: DefaultSiteURL,
		br: &browser{
			baseDelay: 1500 * time.Millisecond,
			jitter:    700 * time.Millisecond,
			retries:   4,
			timeout:   90 * time.Second,
		},
		books: map[string]*bookPage{},
	}
	for _, o := range opts {
		o(s)
	}
	if s.br.show && s.br.timeout < 5*time.Minute {
		// A person solving a check by hand needs more than a minute and a half.
		s.br.timeout = 5 * time.Minute
	}
	return s
}

// Close shuts the browser down, if it was ever started.
func (s *Source) Close() error { return s.br.close() }

// ID implements novel.Source.
func (s *Source) ID() string { return SourceID }

// Supports implements novel.Source.
func (s *Source) Supports(rawURL string) bool {
	host, _, ok := splitURL(rawURL)
	return ok && isSiteHost(host)
}

// ParseRef implements novel.Source: a link to a book or to any of its chapters
// gives the book's slug.
func (s *Source) ParseRef(rawURL string) (string, bool) {
	host, path, ok := splitURL(rawURL)
	if !ok || !isSiteHost(host) {
		return "", false
	}
	m := novelPath.FindStringSubmatch(path)
	if m == nil {
		return "", false
	}
	return m[1], true
}

var (
	novelPath   = regexp.MustCompile(`^/novel/([a-z0-9][a-z0-9-]*)(?:/|$)`)
	chapterNum  = regexp.MustCompile(`/chapter-(\d+)/?$`)
	chapterHead = regexp.MustCompile(`(?i)^\s*chapter\s+(\d+(?:\.\d+)?)\s*(?:[:.\-–—]\s*)?(.*)$`)
)

// splitURL returns the host and path of a link, accepting one without a scheme.
func splitURL(raw string) (host, path string, ok bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, " \t") {
		return "", "", false
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", "", false
	}
	return strings.ToLower(u.Hostname()), u.EscapedPath(), true
}

func isSiteHost(host string) bool {
	host = strings.TrimPrefix(host, "www.")
	return host == "freewebnovel.com"
}

// bookPage is what the book page yields, straight from the browser.
type bookPage struct {
	Title         string   `json:"title"`
	Authors       []string `json:"authors"`
	Genres        []string `json:"genres"`
	Status        string   `json:"status"`
	OriginalLang  string   `json:"originalLang"`
	Description   string   `json:"description"`
	Cover         string   `json:"cover"`
	TotalChapters int      `json:"totalChapters"`
	PageSize      int      `json:"pageSize"`
	TotalPages    int      `json:"totalPages"`
}

// Search implements novel.Source.
func (s *Source) Search(ctx context.Context, query string) ([]novel.Book, error) {
	var found []struct {
		Slug     string   `json:"slug"`
		Title    string   `json:"title"`
		Authors  []string `json:"authors"`
		Genres   []string `json:"genres"`
		Cover    string   `json:"cover"`
		Chapters int      `json:"chapters"`
	}
	u := s.site + "/search?keyword=" + url.QueryEscape(query)
	if err := s.br.visit(ctx, u, jsSearchReady, jsSearch, &found); err != nil {
		return nil, err
	}
	out := make([]novel.Book, 0, len(found))
	for _, f := range found {
		out = append(out, novel.Book{
			ID:       f.Slug,
			Title:    f.Title,
			Authors:  f.Authors,
			Genres:   f.Genres,
			Language: Language,
			CoverURL: f.Cover,
			URL:      s.bookURL(f.Slug),
			Editions: []novel.Edition{{Chapters: f.Chapters}},
		})
	}
	return out, nil
}

// Book implements novel.Source.
//
// The site has no notion of competing translations, so a book comes back with
// a single unnamed edition holding every chapter.
func (s *Source) Book(ctx context.Context, bookID string) (*novel.Book, error) {
	p, err := s.bookPage(ctx, bookID)
	if err != nil {
		return nil, err
	}
	return &novel.Book{
		ID:          bookID,
		Title:       p.Title,
		Authors:     p.Authors,
		Genres:      p.Genres,
		Description: p.Description,
		Language:    Language,
		CoverURL:    p.Cover,
		URL:         s.bookURL(bookID),
		Editions:    []novel.Edition{{Chapters: p.TotalChapters}},
	}, nil
}

func (s *Source) bookURL(slug string) string { return s.site + "/novel/" + slug }

func (s *Source) bookPage(ctx context.Context, bookID string) (*bookPage, error) {
	s.mu.Lock()
	cached, ok := s.books[bookID]
	s.mu.Unlock()
	if ok {
		return cached, nil
	}

	var p bookPage
	if err := s.br.visit(ctx, s.bookURL(bookID), jsBookReady, jsBook, &p); err != nil {
		return nil, wrapNotFound(err)
	}
	if p.Title == "" {
		return nil, fmt.Errorf("freewebnovel: %s: the book page has no title — has the layout changed?", bookID)
	}
	s.mu.Lock()
	s.books[bookID] = &p
	s.mu.Unlock()
	return &p, nil
}

// Chapters implements novel.Source.
//
// The book page shows only the first few dozen chapters; the rest come from
// the same requests the page's own pager makes, sent from inside the page.
func (s *Source) Chapters(ctx context.Context, bookID, editionID string) ([]novel.ChapterInfo, error) {
	p, err := s.bookPage(ctx, bookID)
	if err != nil {
		return nil, err
	}
	// The list requests are same-origin calls made by the page; make sure the
	// tab is on the site, which it is not when the book page came from memory.
	if !s.br.onSite(s.site) {
		var ignored bookPage
		if err := s.br.visit(ctx, s.bookURL(bookID), jsBookReady, jsBook, &ignored); err != nil {
			return nil, wrapNotFound(err)
		}
	}

	const pageSize = 200 // the most the site will hand out at once
	var out []novel.ChapterInfo
	seen := map[string]bool{}
	for page := 1; ; page++ {
		var res struct {
			TotalPage int `json:"totalPage"`
			Items     []struct {
				Href  string `json:"href"`
				Title string `json:"title"`
			} `json:"items"`
		}
		path := "/novel/" + bookID
		what := fmt.Sprintf("chapter list, page %d", page)
		if err := s.br.eval(ctx, what, jsChapterPage, &res, path, page, pageSize); err != nil {
			return nil, err
		}
		for _, it := range res.Items {
			id := strings.TrimPrefix(it.Href, path+"/")
			if id == it.Href || seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, chapterInfo(id, it.Title, len(out)+1))
		}
		if page >= res.TotalPage || len(res.Items) == 0 {
			break
		}
	}
	if len(out) == 0 && p.TotalChapters > 0 {
		return nil, fmt.Errorf("freewebnovel: %s: the book has %d chapters but the list came back empty", bookID, p.TotalChapters)
	}
	return out, nil
}

// chapterInfo builds a list entry. The number comes from the title when it
// carries one — "Chapter 12: The Name" — and from the address otherwise.
func chapterInfo(id, title string, index int) novel.ChapterInfo {
	ci := novel.ChapterInfo{ID: id, Index: index, Name: strings.TrimSpace(title)}
	if m := chapterHead.FindStringSubmatch(title); m != nil {
		ci.Number, ci.Name = m[1], strings.TrimSpace(m[2])
	} else if m := chapterNum.FindStringSubmatch("/" + id); m != nil {
		ci.Number = m[1]
	}
	return ci
}

// rawChapter is what the cache keeps: the chapter text as the browser showed it
// once the page's scripts had put it in order. It is the closest thing to "the
// site's own response" there is, since the response as sent is not readable.
type rawChapter struct {
	ID    string `json:"id"`
	Index int    `json:"index"`
	URL   string `json:"url"`
	Title string `json:"title"`
	HTML  string `json:"html"`
}

// Chapter implements novel.Source.
func (s *Source) Chapter(ctx context.Context, bookID, editionID string, ci novel.ChapterInfo) (*novel.Chapter, error) {
	if ci.ID == "" {
		return nil, fmt.Errorf("freewebnovel: chapter %d has no address", ci.Index)
	}
	u := s.bookURL(bookID) + "/" + ci.ID
	var got struct {
		State string `json:"state"`
		Title string `json:"title"`
		HTML  string `json:"html"`
	}
	if err := s.br.visit(ctx, u, jsChapterReady, jsChapter, &got); err != nil {
		return nil, wrapNotFound(err)
	}
	switch got.State {
	case "ok":
	case "error":
		return nil, fmt.Errorf("freewebnovel: %s: the page could not put the chapter text in order", u)
	default:
		return nil, fmt.Errorf("freewebnovel: %s: no chapter text on the page (%s)", u, got.State)
	}
	if strings.TrimSpace(got.HTML) == "" {
		return nil, fmt.Errorf("freewebnovel: %s: the chapter is empty", u)
	}

	rc := rawChapter{ID: ci.ID, Index: ci.Index, URL: u, Title: got.Title, HTML: got.HTML}
	raw, err := json.Marshal(rc)
	if err != nil {
		return nil, err
	}
	ch := rc.chapter(raw)
	// The list's title is the one the reader picked from; keep it.
	ch.Info = ci
	return ch, nil
}

func (rc rawChapter) chapter(raw []byte) *novel.Chapter {
	info := chapterInfo(rc.ID, rc.Title, rc.Index)
	return &novel.Chapter{Info: info, Content: markup.HTML(dropWatermarks(rc.HTML)), Raw: raw}
}

// DecodeChapter implements novel.Source: it restores a chapter from the cache.
func (s *Source) DecodeChapter(raw []byte) (*novel.Chapter, error) {
	var rc rawChapter
	if err := json.Unmarshal(raw, &rc); err != nil {
		return nil, fmt.Errorf("freewebnovel: chapter from cache: %w", err)
	}
	return rc.chapter(raw), nil
}

// Fetch implements novel.Source: covers and illustrations, downloaded by the
// browser so they carry the same cookies as the pages.
func (s *Source) Fetch(ctx context.Context, rawURL string) ([]byte, string, error) {
	target, err := url.Parse(rawURL)
	if err != nil {
		return nil, "", fmt.Errorf("freewebnovel: bad picture address %q: %w", rawURL, err)
	}
	base, _ := url.Parse(s.site + "/")
	target = base.ResolveReference(target)

	if !s.br.onSite(s.site) {
		var ignored struct{}
		if err := s.br.visit(ctx, s.site+"/", `() => !!document.body`, `() => ({})`, &ignored); err != nil {
			return nil, "", err
		}
	}

	var res struct {
		Status int    `json:"status"`
		Type   string `json:"type"`
		Data   string `json:"data"`
	}
	if err := s.br.eval(ctx, "picture "+target.String(), jsFetch, &res, target.String()); err != nil {
		return nil, "", err
	}
	switch {
	case res.Status == 404:
		return nil, "", fmt.Errorf("freewebnovel: %s: %w", target, novel.ErrNotFound)
	case res.Status != 200:
		return nil, "", fmt.Errorf("freewebnovel: %s: HTTP %d", target, res.Status)
	}
	data, err := base64.StdEncoding.DecodeString(res.Data)
	if err != nil {
		return nil, "", fmt.Errorf("freewebnovel: %s: %w", target, err)
	}
	return data, res.Type, nil
}

// wrapNotFound turns the browser's "Page not found" into novel.ErrNotFound.
func wrapNotFound(err error) error {
	if errors.Is(err, errNotFound) {
		return fmt.Errorf("%w: %w", novel.ErrNotFound, err)
	}
	return err
}
