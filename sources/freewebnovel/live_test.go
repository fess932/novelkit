package freewebnovel_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/fess932/novelkit/novel"
	"github.com/fess932/novelkit/sources/freewebnovel"
)

// TestLive goes to the real site through a real browser. Off by default:
//
//	FREEWEBNOVEL_LIVE=1 go test -run TestLive -v ./sources/freewebnovel/
func TestLive(t *testing.T) {
	if os.Getenv("FREEWEBNOVEL_LIVE") == "" {
		t.Skip("set FREEWEBNOVEL_LIVE=1 to run against the real site")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	src := freewebnovel.NewSource(
		freewebnovel.WithThrottle(time.Second, 300*time.Millisecond),
		freewebnovel.WithVisibleBrowser(os.Getenv("FREEWEBNOVEL_SHOW") != ""),
		freewebnovel.WithNotifier(func(n freewebnovel.Notice) { t.Logf("notice: %s", n.Message) }),
	)
	defer src.Close()

	const slug = "shadow-slave"
	book, err := src.Book(ctx, slug)
	if err != nil {
		t.Fatalf("Book: %v", err)
	}
	t.Logf("book: %q by %v, genres %v, %d chapters, cover %s", book.Title, book.Authors, book.Genres, book.Editions[0].Chapters, book.CoverURL)
	t.Logf("blurb: %.200s", book.Description)
	if book.Title == "" || book.Language != "en" || book.Editions[0].Chapters < 100 {
		t.Fatalf("unexpected book: %+v", book)
	}

	list, err := src.Chapters(ctx, slug, "")
	if err != nil {
		t.Fatalf("Chapters: %v", err)
	}
	t.Logf("chapters: %d; first %+v; last %+v", len(list), list[0], list[len(list)-1])
	if len(list) != book.Editions[0].Chapters {
		t.Errorf("list has %d chapters, the page says %d", len(list), book.Editions[0].Chapters)
	}

	for _, ci := range []novel.ChapterInfo{list[0], list[499]} {
		ch, err := src.Chapter(ctx, slug, "", ci)
		if err != nil {
			t.Fatalf("Chapter %s: %v", ci.ID, err)
		}
		text := ch.Content.PlainText()
		t.Logf("%s: %d chars, starts %.150q", ch.Info.Title(), len(text), text)
		if len(text) < 2000 {
			t.Errorf("%s: suspiciously short", ci.ID)
		}
		again, err := src.DecodeChapter(ch.Raw)
		if err != nil || again.Content.PlainText() != text {
			t.Errorf("%s: does not survive the cache: %v", ci.ID, err)
		}
	}

	data, ctype, err := src.Fetch(ctx, book.CoverURL)
	if err != nil {
		t.Fatalf("Fetch cover: %v", err)
	}
	t.Logf("cover: %d bytes, %s", len(data), ctype)

	found, err := src.Search(ctx, "shadow slave")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(found) == 0 || !strings.EqualFold(found[0].ID, slug) {
		t.Errorf("search: %+v", found)
	}

	if _, err := src.Book(ctx, "no-such-book-at-all-xyz"); err == nil {
		t.Error("a missing book was found")
	} else {
		t.Logf("missing book: %v", err)
	}
}
