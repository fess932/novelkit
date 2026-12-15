package all

import (
	"io"
	"os"
	"testing"
)

func TestEverySourceDirectoryIsBuilt(t *testing.T) {
	sites := New(Options{Browser: "http://localhost:9222", RanobelibToken: "t"})
	built := map[string]bool{}
	for _, s := range sites {
		if s.Language == "" || built[s.ID()] {
			t.Errorf("%s: language %q, or the ID twice", s.ID(), s.Language)
		}
		built[s.ID()] = true
		if c, ok := s.Source.(io.Closer); ok {
			_ = c.Close()
		}
	}
	dirs, err := os.ReadDir("..")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range dirs {
		if d.IsDir() && d.Name() != "all" && !built[d.Name()] {
			t.Errorf("sources/%s is not built by all.New", d.Name())
		}
	}
}

func TestRemoteBrowser(t *testing.T) {
	if !RemoteBrowser("http://chrome:9222") || !RemoteBrowser("ws://x") || RemoteBrowser("/usr/bin/chromium") || RemoteBrowser("") {
		t.Fatal("remote browser address misread")
	}
}
