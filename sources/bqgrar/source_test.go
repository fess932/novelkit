package bqgrar

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/fess932/novelkit/novel"
)

func TestReferences(t *testing.T) {
	s := NewSource()
	defer s.Close()
	for raw, want := range map[string]string{
		"https://www.bqgrar.cc/info/94925/":              "94925",
		"bqgrar.cc/info/94925":                           "94925",
		"https://m.bqgrar.cc/info/94925/1.html?x=1#text": "94925",
		"https://www.bqg941.xyz/info/1/":                 "https://www.bqg941.xyz/info/1/",
		"http://bqg78.com/info/1/2_3.html":               "http://bqg78.com/info/1/",
		" https://WWW.BQG12345.NET/info/42? ":            "https://www.bqg12345.net/info/42/",
		"https://www.bqg941.xyz/#/book/3668/":            "https://www.bqg941.xyz/#/book/3668/",
		"www.bqg941.xyz/#/book/3668/12.html":             "https://www.bqg941.xyz/#/book/3668/",
	} {
		id, ok := s.ParseRef(raw)
		if !ok || id != want || !s.Supports(raw) {
			t.Errorf("ParseRef(%q) = %q, %v", raw, id, ok)
		}
	}
	for _, raw := range []string{"https://bqgrar.cc/", "https://bqgrar.cc/info/94925/garbage", "https://bqgrar.cc/info/94925/1.html/extra", "https://bqgrar.cc.evil.test/info/94925/", "https://evil.test/info/94925/", "ftp://bqgrar.cc/info/94925/", "https://user@bqgrar.cc/info/94925/", "https://bqgrar.cc/info/../1.html", "https://www.bqg941.xyz/#/book/x/", "https://www.bqg941.xyz/a/#/book/3668/", "https://www.bqg941.xyz/#/book/3668/1.html/x"} {
		if id, ok := s.ParseRef(raw); ok {
			t.Errorf("accepted %q: %q", raw, id)
		}
	}
	if !s.Supports("https://bqgrar.cc/") {
		t.Error("site root must be recognised, even without a book ID")
	}
	if _, err := s.Book(context.Background(), "../94925"); !errors.Is(err, novel.ErrBadReference) {
		t.Errorf("bad ID: %v", err)
	}
	if _, err := s.Search(context.Background(), "test"); !errors.Is(err, novel.ErrUnsupported) {
		t.Errorf("search: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestDomainIsolationAndResume(t *testing.T) {
	s := NewSource()
	defer s.Close()
	var registry novel.Registry
	registry.Register(s)
	ids := map[string]bool{}
	for _, host := range []string{"bqg941.xyz", "bqg78.com", "bqgfuture.org"} {
		link := "https://" + host + "/info/94925/"
		src, id, err := registry.Resolve(link + "2.html?tracking=1#text")
		if err != nil || src != s || ids[id] {
			t.Fatalf("resolve %s: %q, %v", link, id, err)
		}
		ids[id] = true
		fixture := strings.Replace(bookFixture, "测试小说", host, 1)
		p, err := parseBook(fixture, id)
		if err != nil {
			t.Fatal(err)
		}
		if p.book.ID != id || p.book.URL != link || p.book.CoverURL != "https://"+host+"/bookimg/test.jpg" || len(p.chapters) != 3 {
			t.Fatalf("wrong origin or chapters: %+v", p)
		}
		s.books[id] = p
		// Persisting the ID alone must preserve the destination in a new process.
		raw, err := json.Marshal(id)
		if err != nil {
			t.Fatal(err)
		}
		var restored string
		if err := json.Unmarshal(raw, &restored); err != nil {
			t.Fatal(err)
		}
		fresh := NewSource()
		got, ok := fresh.ParseRef(restored)
		fresh.Close()
		if !ok || got != id || bookURL(restored)+p.chapters[1].ID != link+"2.html" {
			t.Fatalf("resume lost origin: %q", restored)
		}
	}
	for id := range ids {
		b, err := s.Book(context.Background(), id)
		if err != nil || !strings.Contains(id, b.Title) {
			t.Fatalf("book cache mixed domains: %+v, %v", b, err)
		}
	}
	if bookURL("94925") != DefaultSiteURL+"/info/94925/" {
		t.Fatal("legacy job URL changed")
	}
}

func TestRejectUnrelatedDomainsAndInvalidIDs(t *testing.T) {
	s := NewSource()
	defer s.Close()
	for _, host := range []string{"bqgrar.cc.evil.test", "evilbqg941.xyz", "bqg941.xyz.evil", "x.bqg78.com", "bqg78.com:8080", "bqg-78.com"} {
		if s.Supports("https://" + host + "/info/1/") {
			t.Errorf("accepted unrelated host %q", host)
		}
	}
	for _, id := range []string{"../1", "https://evil.test/info/1/", "https://bqg78.com/info/1/?x=1", "https://bqg78.com/info/1/2.html", "https://bqg78.com/info/1/../2/"} {
		if _, err := s.Book(context.Background(), id); !errors.Is(err, novel.ErrBadReference) {
			t.Errorf("Book(%q): %v", id, err)
		}
		if _, err := s.Chapter(context.Background(), id, "", novel.ChapterInfo{ID: "1.html"}); err == nil {
			t.Errorf("Chapter accepted %q", id)
		}
	}
}

const bookFixture = `<html><head>
<meta property="og:novel:book_name" content="测试小说">
<meta property="og:novel:author" content="测试作者">
<meta property="og:novel:category" content="科幻">
<meta property="og:image" content="/bookimg/test.jpg">
<meta property="og:description" content="truncated">
</head><body><div class="info"><h1>测试小说</h1>
<a href="202.html">Latest chapter</a>
<div class="intro"><dl><dt>内容简介：</dt><dd>完整<span class="noshow">简介</span><span class="allshow">展开全部&gt;&gt;</span></dd></dl></div>
</div><div class="listmain"><dl>
<dd><a href="./1.html">001-开始</a></dd>
<dd><a href="/info/94925/2.html">作者的话</a></dd>
<dd><a href="./1.html">duplicate</a></dd>
<dd><a href="https://evil.test/info/94925/3.html">foreign</a></dd>
<dd><a href="/info/12345/3.html">another book</a></dd>
<dd><a href="javascript:more()">expand</a></dd>
<dd><a href="./3.html">002-结局</a></dd>
</dl></div></body></html>`

func TestParseBook(t *testing.T) {
	p, err := parseBook(bookFixture, "94925")
	if err != nil {
		t.Fatal(err)
	}
	b := p.book
	if b.Title != "测试小说" || b.Language != "zh" || b.Authors[0] != "测试作者" || b.Description != "完整简介" || b.CoverURL != DefaultSiteURL+"/bookimg/test.jpg" {
		t.Fatalf("book: %+v", b)
	}
	if len(p.chapters) != 3 || b.Editions[0].Chapters != 3 {
		t.Fatalf("chapters: %+v", p.chapters)
	}
	for i, c := range p.chapters {
		if c.Index != i+1 || c.Number != "" {
			t.Errorf("chapter: %+v", c)
		}
	}
	if p.chapters[1].Name != "作者的话" || p.chapters[2].ID != "3.html" {
		t.Fatalf("order or author note lost: %+v", p.chapters)
	}
	if _, err := parseBook(`<h1>Book</h1><div class="listmain"></div>`, "1"); err == nil {
		t.Error("empty chapter list accepted")
	}
	if _, err := parseBook(`<h1>Book</h1>`, "1"); err == nil {
		t.Error("missing chapter list accepted")
	}
}

const chapterFixture = `<html><head><title>笔趣阁</title></head><body>
<h1 id="title">001-开始</h1><div id="chaptercontent">
　　第一段。<br><br>　　第二段<strong>重点</strong>。<br><br>
请收藏本站：https://www.example.test 手机版：https://m.example.test<br><br>
<script>bad()</script><div class="readinline"><a href="javascript:bookmark()">加入书签</a></div></div></body></html>`

func TestChapterCleanupAndCache(t *testing.T) {
	raw, err := json.Marshal(rawChapter{Info: novel.ChapterInfo{ID: "1.html", Index: 1, Name: "001-开始"}, URL: "https://reader.test/#/book/98216/1.html", HTML: chapterFixture})
	if err != nil {
		t.Fatal(err)
	}
	s := NewSource()
	defer s.Close()
	ch, err := s.DecodeChapter(raw)
	if err != nil {
		t.Fatal(err)
	}
	got := ch.Content.XHTML(novel.DropImages)
	if !strings.Contains(got, "<p>第一段。</p>") || !strings.Contains(got, "第二段<strong>重点</strong>。") {
		t.Fatalf("paragraphs: %s", got)
	}
	for _, unwanted := range []string{"请收藏本站", "example.test", "加入书签", "bad()", "001-开始"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("unwanted %q in %s", unwanted, got)
		}
	}
	if ch.Info.Name != "001-开始" || ch.Info.Index != 1 || string(ch.Raw) != string(raw) {
		t.Fatalf("cache changed metadata or raw: %+v", ch.Info)
	}
	for _, bad := range []string{`not json`, `{}`, `{"info":{"id":"1.html"},"html":"<html>loading</html>"}`} {
		if _, err := s.DecodeChapter([]byte(bad)); err == nil {
			t.Errorf("accepted bad cache: %s", bad)
		}
	}
	if _, err := parseChapter(`<div id="chaptercontent"><div class="readinline">加入书签</div></div>`); err == nil {
		t.Error("empty chapter accepted")
	}
}

func TestCleanupPreservesNarrative(t *testing.T) {
	// A character quoting the site's text is narrative, not a site footer.
	got, err := parseChapter(`<div id="chaptercontent">他说：“请收藏本站：这几个字不属于我们的故事。”<br><br>结束。</div>`)
	if err != nil || !strings.Contains(got, "他说") {
		t.Fatalf("narrative lost: %s, %v", got, err)
	}
}

func TestHashRoutedMirror(t *testing.T) {
	id := "https://www.bqg941.xyz/#/book/3668/"
	page := `<html><body><div class="info"><div class="cover"><img src="//www.bqg941.xyz/bookimg/3/3668.jpg"></div><h1>脑洞大爆炸</h1><div class="small"><span>作者：魔性沧月</span></div></div><div class="listmain"><dl>
<dd><a href="javascript:booklist(id);">↓倒序</a></dd>
<dd><a href="/#/book/3668/1.html">第一章 伽马射线暴</a></dd>
<dd><a href="/#/book/3668/2.html">第二章 脑洞</a></dd>
<dd><a href="/#/book/1/3.html">another book</a></dd>
</dl></div></body></html>`
	p, err := parseBook(page, id)
	if err != nil {
		t.Fatal(err)
	}
	if p.book.Title != "脑洞大爆炸" || len(p.chapters) != 2 || p.chapters[1].ID != "2.html" || p.book.CoverURL != "https://www.bqg941.xyz/bookimg/3/3668.jpg" || len(p.book.Authors) != 1 || p.book.Authors[0] != "魔性沧月" {
		t.Fatalf("wrong book: %+v", p)
	}
	if got := chapterURL(id, "2.html"); got != "https://www.bqg941.xyz/?2.html#/book/3668/2.html" {
		t.Fatalf("chapter URL %q", got)
	}
	if got := chapterURL("https://www.bqgrar.cc/info/94925/", "2.html"); got != "https://www.bqgrar.cc/info/94925/2.html" {
		t.Fatalf("chapter URL %q", got)
	}
}
