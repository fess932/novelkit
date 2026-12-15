// Package browser drives the real Chrome shared by browser-backed sources.
package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
)

// browser drives one real Chrome tab.
//
// The site is not readable with a plain HTTP client: the chapter list is paged
// by a script, and a chapter's paragraphs may arrive shuffled, to be put back in
// order by another script before anyone sees them. So every page is opened in a
// real browser and read only after its scripts have run.
//
// Chrome is started on first use, not when the source is created, so a program
// that merely registers the source never spawns a browser. Requests go out one
// at a time with a pause between them, like the other sources.
type Browser struct {
	Bin       string // path to Chrome; empty means look it up, or download Chromium
	Remote    string // DevTools address of a browser running elsewhere; empty means start one
	Show      bool   // a visible window, e.g. to get past a challenge by hand
	BaseDelay time.Duration
	Jitter    time.Duration
	Retries   int
	Timeout   time.Duration
	Notify    func(Notice)

	mu      sync.Mutex // one page load at a time
	lnch    *launcher.Launcher
	b       *rod.Browser
	page    *rod.Page
	last    time.Time
	started bool
}

// ErrNotFound is what a "Page not found" page turns into.
var ErrNotFound = errors.New("page not found")

func (br *Browser) emit(n Notice) {
	if br.Notify != nil {
		br.Notify(n)
	}
}

// start launches Chrome. Called with br.mu held.
func (br *Browser) start() error {
	if br.started {
		return nil
	}
	if br.Remote != "" {
		return br.connect()
	}
	bin := br.Bin
	if bin == "" {
		if path, ok := launcher.LookPath(); ok {
			bin = path
		}
	}
	if bin == "" {
		br.emit(Notice{Kind: "browser", Message: "no Chrome found: downloading Chromium (once)"})
		path, err := launcher.NewBrowser().Get()
		if err != nil {
			return fmt.Errorf("browser: no Chrome or Edge found and Chromium could not be downloaded: %w", err)
		}
		bin = path
	}

	l := launcher.New().
		Bin(bin).
		Headless(!br.Show).
		// Without this the page can tell it is driven by automation, and
		// Cloudflare is quick to notice.
		Set("disable-blink-features", "AutomationControlled").
		Set("window-size", "1280,900")
	controlURL, err := l.Launch()
	if err != nil {
		return fmt.Errorf("browser: starting the browser (%s): %w", bin, err)
	}
	b := rod.New().ControlURL(controlURL)
	if err := b.Connect(); err != nil {
		l.Kill()
		return fmt.Errorf("browser: connecting to the browser: %w", err)
	}
	page, err := b.Page(proto.TargetCreateTarget{URL: "about:blank"})
	if err != nil {
		_ = b.Close()
		l.Kill()
		return fmt.Errorf("browser: opening a tab: %w", err)
	}
	disguise(page)
	br.lnch, br.b, br.page, br.started = l, b, page, true
	return nil
}

// connect attaches to the browser at br.Remote. Called with br.mu held.
//
// Chrome answers its DevTools HTTP endpoints only to a Host header that is an
// IP address or localhost, so a container name is resolved here first.
func (br *Browser) connect() error {
	addr, err := byIP(br.Remote)
	if err != nil {
		return fmt.Errorf("browser: browser address %s: %w", br.Remote, err)
	}
	ws := addr
	if !strings.HasPrefix(addr, "ws") {
		if ws, err = launcher.ResolveURL(addr); err != nil {
			return fmt.Errorf("browser: no browser answers at %s: %w", br.Remote, err)
		}
	}
	b := rod.New().ControlURL(ws)
	if err := b.Connect(); err != nil {
		return fmt.Errorf("browser: connecting to the browser at %s: %w", br.Remote, err)
	}
	page, err := b.Page(proto.TargetCreateTarget{URL: "about:blank"})
	if err != nil {
		return fmt.Errorf("browser: opening a tab at %s: %w", br.Remote, err)
	}
	disguise(page)
	br.lnch, br.b, br.page, br.started = nil, b, page, true
	return nil
}

func byIP(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	host, port := u.Hostname(), u.Port()
	if host == "" || host == "localhost" || net.ParseIP(host) != nil {
		return raw, nil
	}
	ips, err := net.LookupIP(host)
	if err != nil || len(ips) == 0 {
		return "", fmt.Errorf("resolving %s: %w", host, err)
	}
	ip := ips[0].String()
	if ips[0].To4() == nil {
		ip = "[" + ip + "]"
	}
	if port != "" {
		ip += ":" + port
	}
	u.Host = ip
	return u.String(), nil
}

// disguise makes headless Chrome say in its User-Agent what a normal one says.
func disguise(page *rod.Page) {
	if ua, err := page.Eval(`() => navigator.userAgent`); err == nil {
		clean := strings.ReplaceAll(ua.Value.Str(), "HeadlessChrome", "Chrome")
		_ = proto.NetworkSetUserAgentOverride{UserAgent: clean, AcceptLanguage: "en-US,en;q=0.9"}.Call(page)
	}
}

// drop forgets a remote browser after a failure, so the next request connects
// again: it may have been restarted. Called with br.mu held.
func (br *Browser) drop() {
	if br.Remote == "" || !br.started {
		return
	}
	_ = br.page.Close()
	br.started = false
}

// close shuts the browser down. Safe to call more than once and when it never started.
func (br *Browser) Close() error {
	br.mu.Lock()
	defer br.mu.Unlock()
	if !br.started {
		return nil
	}
	if br.lnch == nil {
		br.started = false
		return br.page.Close()
	}
	err := br.b.Close()
	br.lnch.Kill()
	br.lnch.Cleanup()
	br.started = false
	return err
}

// wait holds the pause before the next page load. Called with br.mu held.
func (br *Browser) wait(ctx context.Context) error {
	pause := br.BaseDelay
	if br.Jitter > 0 {
		pause += rand.N(br.Jitter)
	}
	if elapsed := time.Since(br.last); elapsed < pause {
		return sleep(ctx, pause-elapsed)
	}
	return nil
}

// visit opens a page, waits until its scripts have done their work and runs
// extract on it, decoding the result into out.
//
// ready is a JavaScript function returning true once the page is usable; it
// keeps being polled, which is also how a Cloudflare challenge is sat out.
// Network failures and pages that never became ready are retried; a missing
// page is not.
func (br *Browser) Visit(ctx context.Context, url, ready, extract string, out any) error {
	br.mu.Lock()
	defer br.mu.Unlock()
	if err := br.start(); err != nil {
		return err
	}

	var lastErr error
	for attempt := 0; ; attempt++ {
		if err := br.wait(ctx); err != nil {
			return err
		}
		err := br.attempt(ctx, url, ready, extract, out)
		if err == nil || errors.Is(err, ErrNotFound) || ctx.Err() != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		lastErr = err
		br.drop()
		if attempt >= br.Retries {
			return lastErr
		}
		if err := br.start(); err != nil {
			lastErr = err
		}
		wait := min(time.Duration(1<<uint(attempt+1))*time.Second, 30*time.Second)
		br.emit(Notice{Kind: "retry", Message: err.Error(), Wait: wait, Attempt: attempt + 1})
		if err := sleep(ctx, wait); err != nil {
			return err
		}
	}
}

// attempt is one try of visit. Called with br.mu held.
func (br *Browser) attempt(ctx context.Context, url, ready, extract string, out any) error {
	br.last = time.Now()
	page := br.page.Context(ctx).Timeout(br.Timeout)
	defer page.CancelTimeout()

	if err := page.Navigate(url); err != nil {
		return fmt.Errorf("browser: opening %s: %w", url, err)
	}
	if err := page.WaitLoad(); err != nil {
		return fmt.Errorf("browser: loading %s: %w", url, err)
	}

	if err := br.waitReady(ctx, page, url, ready); err != nil {
		return err
	}

	res, err := page.Eval(extract)
	if err != nil {
		return fmt.Errorf("browser: reading %s: %w", url, err)
	}
	raw, err := json.Marshal(res.Value)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("browser: reading %s: %w", url, err)
	}
	return nil
}

// waitReady polls the page until ready() holds. A challenge page keeps the
// tab busy and then redirects to the real one, so polling sits it out too.
func (br *Browser) waitReady(ctx context.Context, page *rod.Page, url, ready string) error {
	probe := `() => {
		const title = document.title || '';
		if (/^Page not found/i.test(title)) return 'missing';
		if (/just a moment|attention required/i.test(title)) return 'challenge';
		return (` + ready + `)() ? 'ready' : 'waiting';
	}`
	challenged := false
	for {
		res, err := page.Eval(probe)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil && page.GetContext().Err() != nil:
			return fmt.Errorf("browser: %s did not get ready in %v", url, br.Timeout)
		case err != nil:
			// The page navigated away under us, e.g. a challenge finishing: poll again.
		case res.Value.Str() == "ready":
			return nil
		case res.Value.Str() == "missing":
			return fmt.Errorf("browser: %s: %w", url, ErrNotFound)
		case res.Value.Str() == "challenge" && !challenged:
			challenged = true
			msg := "the site is checking the browser (Cloudflare), waiting"
			if !br.Show {
				msg += "; if it never passes, try --show-browser"
			}
			br.emit(Notice{Kind: "challenge", Message: msg})
		}
		select {
		case <-page.GetContext().Done():
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("browser: %s did not get ready in %v", url, br.Timeout)
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// eval runs a script on the page that is already open, with the same pacing
// and retries as a page load. It is for requests the page itself makes — the
// chapter list pages, pictures — which then carry the browser's cookies.
func (br *Browser) Eval(ctx context.Context, what, js string, out any, args ...any) error {
	br.mu.Lock()
	defer br.mu.Unlock()
	if err := br.start(); err != nil {
		return err
	}

	var lastErr error
	for attempt := 0; ; attempt++ {
		if err := br.wait(ctx); err != nil {
			return err
		}
		br.last = time.Now()
		page := br.page.Context(ctx).Timeout(br.Timeout)
		res, err := page.Eval(js, args...)
		page.CancelTimeout()
		if err == nil {
			raw, err := json.Marshal(res.Value)
			if err != nil {
				return err
			}
			return json.Unmarshal(raw, out)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		lastErr = fmt.Errorf("browser: %s: %w", what, err)
		if attempt >= br.Retries {
			return lastErr
		}
		wait := min(time.Duration(1<<uint(attempt+1))*time.Second, 30*time.Second)
		br.emit(Notice{Kind: "retry", Message: lastErr.Error(), Wait: wait, Attempt: attempt + 1})
		if err := sleep(ctx, wait); err != nil {
			return err
		}
	}
}

// onSite reports whether the open tab is already on the site, so a same-origin
// fetch from it will work.
func (br *Browser) OnSite(site string) bool {
	br.mu.Lock()
	defer br.mu.Unlock()
	if !br.started {
		return false
	}
	info, err := br.page.Info()
	return err == nil && strings.HasPrefix(info.URL, site)
}

func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Notice reports a wait, retry, or browser startup to the caller.
type Notice struct {
	Kind    string
	Message string
	Wait    time.Duration
	Attempt int
}

// New creates a browser without starting it.
func New() *Browser {
	return &Browser{BaseDelay: 1500 * time.Millisecond, Jitter: 700 * time.Millisecond, Retries: 4, Timeout: 90 * time.Second}
}
