package freewebnovel

import (
	"regexp"
	"strings"
)

// The site slips a short line naming itself into chapters ("Stay with
// freewebnovel", "Read more stories at freewebnovel.com"), now as a paragraph
// of its own, now stuck to the end of a real one. Removing book text would be
// worse than leaving a line in, so only narrow shapes are cut: a short last
// phrase that names it after a sentence has plainly ended; a last phrase in the
// site's own form, one capitalised word, a few lowercase ones, a preposition
// and the site ("... x 1,011 Stay updated through freewebnovel.com"), cut from
// that capitalised word only; and a paragraph that is nothing but such a
// phrase - a few words, plain text, no digits, no sentence ending inside, not
// opening as dialogue or a list. Anything else that mentions the site stays.

const (
	maxTailWords  = 12
	maxAloneWords = 10
)

var (
	siteName  = `free\s?web\s?novel(?:\.com)?`
	namesSite = regexp.MustCompile(`(?i)` + siteName)
	element   = regexp.MustCompile(`(?s)<(p|div)>(.*?)</(?:p|div)>\s*`)
	tag       = regexp.MustCompile(`<[^>]*>`)
	promo     = regexp.MustCompile(`^[^\p{P}\d<]*` + siteName + `[^\d<]*?[.!]?$`)
	promoTail = regexp.MustCompile(`^(.*\S)\s+\p{Lu}[\p{Ll}'’]*(?:\s+[\p{Ll}'’]+){0,5}\s+(?:on|at|through|via|from|with)\s+` + siteName + `[.!]?\s*$`)
	tail      = regexp.MustCompile(`(?is)^(.*[.!?…"”»’)\]*])\s+([^<.!?…"”»]*` + siteName + `[^<.!?…"”»]*?)[.!]?\s*$`)
)

func dropWatermarks(h string) string {
	if !namesSite.MatchString(h) {
		return h
	}
	return element.ReplaceAllStringFunc(h, func(el string) string {
		m := element.FindStringSubmatch(el)
		inner := m[2]
		if !namesSite.MatchString(inner) {
			return el
		}
		if t := tail.FindStringSubmatch(inner); t != nil && len(strings.Fields(t[2])) <= maxTailWords {
			return strings.Replace(el, inner, t[1], 1)
		}
		if t := promoTail.FindStringSubmatch(inner); t != nil && !strings.Contains(t[0][len(t[1]):], "<") {
			return strings.Replace(el, inner, t[1], 1)
		}
		text := strings.TrimSpace(inner)
		if promo.MatchString(text) && len(strings.Fields(text)) <= maxAloneWords {
			return ""
		}
		return el
	})
}
