package freewebnovel

import "testing"

func TestDropWatermarks(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"<p>He ran.</p>\n<p>Stay with freewebnovel</p>\n<p>She hid.</p>", "<p>He ran.</p>\n<p>She hid.</p>"},
		{"<p>Read more stories at freewebnovel.com</p>", ""},
		{"<p>Your journey continues on freewebnovel.com</p>", ""},
		{"<p>Experience the best from freewebnovel</p>", ""},
		{"<p>\"CEMENT! CEMENT!\" the golem insisted. Stay with freewebnovel</p>", "<p>\"CEMENT! CEMENT!\" the golem insisted.</p>"},
		{"<p>In the end, he reached out his hand. Your journey continues on freewebnovel.</p>", "<p>In the end, he reached out his hand.</p>"},
		{"<p>“Could you name five?” Join us on freewebnovel</p>", "<p>“Could you name five?”</p>"},
		{"<p> – 1st Grade Mana Stones x 1,011 Stay updated through freewebnovel.com </p>", "<p> – 1st Grade Mana Stones x 1,011</p>"},
		{"<p>He nodded and left the hall Your journey continues on freewebnovel</p>", "<p>He nodded and left the hall</p>"},
		// A capital inside the site's phrase: the junk stays, the text is never cut.
		{"<p>Mana x 3 Explore More Stories at freewebnovel.com</p>", "<p>Mana x 3 Explore More</p>"},
		// Not the site's form: no preposition right before the name.
		{"<p>Mana x 3 Stay updated freewebnovel</p>", "<p>Mana x 3 Stay updated freewebnovel</p>"},
		// A long paragraph that mentions the site in the middle is the book's.
		{"<p>He opened freewebnovel on his phone and read the whole night, chapter after chapter, until dawn came. Then he slept.</p>",
			"<p>He opened freewebnovel on his phone and read the whole night, chapter after chapter, until dawn came. Then he slept.</p>"},
		{"<p>Nothing to see here.</p>", "<p>Nothing to see here.</p>"},
		{"<p>He smiled. <em>Read at</em> freewebnovel</p>", "<p>He smiled. <em>Read at</em> freewebnovel</p>"},
	} {
		if got := dropWatermarks(c.in); got != c.want {
			t.Errorf("\nin:   %q\ngot:  %q\nwant: %q", c.in, got, c.want)
		}
	}
}
