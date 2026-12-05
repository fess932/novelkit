package freewebnovel

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/fess932/novelkit/novel"
)

func TestParseRef(t *testing.T) {
	s := NewSource()
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"https://freewebnovel.com/novel/shadow-slave", "shadow-slave", true},
		{"https://www.freewebnovel.com/novel/shadow-slave/", "shadow-slave", true},
		{"https://freewebnovel.com/novel/shadow-slave/chapter-12", "shadow-slave", true},
		{"freewebnovel.com/novel/martial-peak?page=3#link1", "martial-peak", true},
		{"https://freewebnovel.com/", "", false},
		{"https://freewebnovel.com/search?keyword=x", "", false},
		{"https://ranobelib.me/ru/book/1--x", "", false},
		{"shadow-slave", "", false},
	}
	for _, c := range cases {
		got, ok := s.ParseRef(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("ParseRef(%q) = %q, %v; want %q, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestSupports(t *testing.T) {
	s := NewSource()
	for _, in := range []string{"https://freewebnovel.com/", "freewebnovel.com/novel/x", "http://www.freewebnovel.com/home"} {
		if !s.Supports(in) {
			t.Errorf("Supports(%q) = false", in)
		}
	}
	// A bare slug or a title belongs to no one in particular: it is not ours.
	for _, in := range []string{"shadow-slave", "Shadow Slave", "https://notfreewebnovel.com/novel/x", "https://ranobelib.me/ru/book/1"} {
		if s.Supports(in) {
			t.Errorf("Supports(%q) = true", in)
		}
	}
}

func TestChapterInfo(t *testing.T) {
	cases := []struct {
		id, title    string
		number, name string
	}{
		{"chapter-1", "Chapter 1: Nightmare Begins", "1", "Nightmare Begins"},
		{"chapter-500", "Chapter 500: ...In the Depths of a Nightmare", "500", "...In the Depths of a Nightmare"},
		{"chapter-7", "Chapter 7", "7", ""},
		{"chapter-8", "Chapter 8 - Dawn", "8", "Dawn"},
		// The site's titles are not always right; the title still wins over
		// the address when it has a number, since that is what readers see.
		{"chapter-3258", "Chapter 3358: Council of Spirits", "3358", "Council of Spirits"},
		{"chapter-3", "Prologue", "3", "Prologue"},
	}
	for _, c := range cases {
		ci := chapterInfo(c.id, c.title, 5)
		if ci.Number != c.number || ci.Name != c.name || ci.ID != c.id || ci.Index != 5 {
			t.Errorf("chapterInfo(%q, %q) = %+v; want number %q name %q", c.id, c.title, ci, c.number, c.name)
		}
	}
}

func TestDecodeChapter(t *testing.T) {
	raw, _ := json.Marshal(rawChapter{
		ID: "chapter-2", Index: 2, URL: "https://freewebnovel.com/novel/x/chapter-2",
		Title: "Chapter 2: Slave Caravan",
		HTML:  "<p>First.</p>\n<p>Second <i>line</i>.</p>",
	})
	ch, err := NewSource().DecodeChapter(raw)
	if err != nil {
		t.Fatal(err)
	}
	if ch.Info.Number != "2" || ch.Info.Name != "Slave Caravan" || ch.Info.Index != 2 {
		t.Errorf("info: %+v", ch.Info)
	}
	if got := ch.Content.XHTML(novel.DropImages); !strings.Contains(got, "<em>line</em>") {
		t.Errorf("xhtml: %s", got)
	}
	if string(ch.Raw) != string(raw) {
		t.Error("Raw must be kept as is")
	}
	if _, err := NewSource().DecodeChapter([]byte("not json")); err == nil {
		t.Error("garbage decoded")
	}
}

func TestCloseWithoutStart(t *testing.T) {
	// Registering the source must not cost a browser, and closing one that
	// never started must be harmless.
	s := NewSource()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}
