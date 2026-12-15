package bqgrar

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// BQGRAR_LIVE=1 NOVELKIT_BROWSER=http://localhost:9222 go test -run TestLive -v ./sources/bqgrar
// Only one chapter is fetched. No full-book download is performed.
func TestLive(t *testing.T) {
	if os.Getenv("BQGRAR_LIVE") == "" {
		t.Skip("set BQGRAR_LIVE=1 to test the real site through Chrome")
	}
	opts := []Option{WithNotifier(func(n Notice) { t.Log(n.Message) })}
	if b := os.Getenv("NOVELKIT_BROWSER"); b != "" {
		if strings.HasPrefix(b, "http") || strings.HasPrefix(b, "ws") {
			opts = append(opts, WithRemoteBrowser(b))
		} else {
			opts = append(opts, WithBrowser(b))
		}
	}
	s := NewSource(opts...)
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	b, err := s.Book(ctx, "94925")
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "我有怪谈笔记" || b.Language != "zh" {
		t.Fatalf("book: %+v", b)
	}
	list, err := s.Chapters(ctx, b.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) < 198 || b.Editions[0].Chapters != len(list) {
		t.Fatalf("chapter count: %d", len(list))
	}
	ch, err := s.Chapter(ctx, b.ID, "", list[0])
	if err != nil {
		t.Fatal(err)
	}
	if len([]rune(ch.Content.PlainText())) < 1000 {
		t.Fatal("chapter is suspiciously short")
	}
	decoded, err := s.DecodeChapter(ch.Raw)
	if err != nil || decoded.Content.PlainText() != ch.Content.PlainText() {
		t.Fatalf("cache round trip: %v", err)
	}
	data, kind, err := s.Fetch(ctx, b.CoverURL)
	if err != nil || len(data) == 0 || !strings.HasPrefix(kind, "image/") {
		t.Fatalf("cover: %d bytes, %s, %v", len(data), kind, err)
	}
	t.Logf("%s: %d chapter entries, first chapter %d runes; cover %d bytes", b.Title, len(list), len([]rune(ch.Content.PlainText())), len(data))
}
