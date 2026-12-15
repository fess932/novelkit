// Package all builds every source novelkit has. A program that takes its
// sources from here reads a new site as soon as it moves to a novelkit that
// has one, with no code of its own to change.
package all

import (
	"strings"
	"time"

	"github.com/fess932/novelkit/internal/browser"
	"github.com/fess932/novelkit/novel"
	"github.com/fess932/novelkit/sources/bqgrar"
	"github.com/fess932/novelkit/sources/freewebnovel"
	"github.com/fess932/novelkit/sources/ranobelib"
)

// Notice is a source's report on pacing, a retry or a slow page.
type Notice = browser.Notice

// Options apply to every source that has the setting. A zero value keeps the
// source's own default.
type Options struct {
	Delay, Jitter time.Duration
	Retries       int
	// Browser is a Chrome executable, or the DevTools address (http://,
	// ws://) of a Chrome running elsewhere. Empty finds an installed one.
	Browser     string
	ShowBrowser bool
	// RanobelibToken is the access token of a signed-in ranobelib account.
	RanobelibToken string
	// Notify, when set, hears every source's notices.
	Notify func(source string, n Notice)
}

// Site is a source and the language its books are written in.
type Site struct {
	novel.Source
	Language string
}

// New builds every source. Browser sources start their browser only when a
// book is asked for; close them with io.Closer when done.
func New(o Options) []Site {
	notify := func(source string) func(Notice) {
		return func(n Notice) {
			if o.Notify != nil {
				o.Notify(source, n)
			}
		}
	}

	rl := []ranobelib.Option{ranobelib.WithNotifier(func(n ranobelib.Notice) { notify(ranobelib.SourceID)(Notice(n)) })}
	fw := []freewebnovel.Option{freewebnovel.WithNotifier(notify(freewebnovel.SourceID)), freewebnovel.WithVisibleBrowser(o.ShowBrowser)}
	bq := []bqgrar.Option{bqgrar.WithNotifier(notify(bqgrar.SourceID)), bqgrar.WithVisibleBrowser(o.ShowBrowser)}
	if o.RanobelibToken != "" {
		rl = append(rl, ranobelib.WithToken(o.RanobelibToken))
	}
	if o.Delay > 0 || o.Jitter > 0 {
		rl = append(rl, ranobelib.WithThrottle(o.Delay, o.Jitter))
		fw = append(fw, freewebnovel.WithThrottle(o.Delay, o.Jitter))
		bq = append(bq, bqgrar.WithThrottle(o.Delay, o.Jitter))
	}
	if o.Retries > 0 {
		rl = append(rl, ranobelib.WithRetries(o.Retries))
		fw = append(fw, freewebnovel.WithRetries(o.Retries))
		bq = append(bq, bqgrar.WithRetries(o.Retries))
	}
	switch {
	case RemoteBrowser(o.Browser):
		fw = append(fw, freewebnovel.WithRemoteBrowser(o.Browser))
		bq = append(bq, bqgrar.WithRemoteBrowser(o.Browser))
	case o.Browser != "":
		fw = append(fw, freewebnovel.WithBrowser(o.Browser))
		bq = append(bq, bqgrar.WithBrowser(o.Browser))
	}

	return []Site{
		{ranobelib.NewSource(rl...), ranobelib.Language},
		{freewebnovel.NewSource(fw...), freewebnovel.Language},
		{bqgrar.NewSource(bq...), bqgrar.Language},
	}
}

// RemoteBrowser reports whether address names a Chrome running elsewhere
// rather than an executable to start.
func RemoteBrowser(address string) bool {
	for _, p := range []string{"http://", "https://", "ws://", "wss://"} {
		if strings.HasPrefix(address, p) {
			return true
		}
	}
	return false
}
