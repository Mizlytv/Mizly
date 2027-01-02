package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadable(t *testing.T) {
	for _, c := range []struct{ raw, lang, want string }{
		{"Zażółć", "pol", "Zażółć"},
		{"Za\xbf\xf3\xb3\xe6 g\xea\x9cl\xb9", "pol", "Zażółć gęślą"},
		{"\xcf\xf0\xe8\xe2\xe5\xf2", "rus", "Привет"},
		{"1\n00:00:01,000 --> 00:00:02,000\n\xcf\xf0\xe8\xe2\xe5\xf2", "", "1\n00:00:01,000 --> 00:00:02,000\nПривет"},
		{"caf\xe9 \x96 \x80", "fre", "café – €"},
		{"caf\xe9", "", "café"},
		{"\xc3\xa9\xc3\xa9 \xff", "pol", "éé ?"},
		{"\xff\xfeZ\x00\x42\x01", "", "Zł"},
		{"\xfe\xff\x00Z\x01\x42", "", "Zł"},
		{"", "pol", ""},
	} {
		if got := string(readable([]byte(c.raw), c.lang)); got != c.want {
			t.Errorf("%q in %q: %q, not %q", c.raw, c.lang, got, c.want)
		}
	}
	for _, p := range oldLetters {
		if n := len([]rune(p.letters)); n != 128 {
			t.Errorf("%s: %d letters", p.langs, n)
		}
	}
}

// A line with a letter that isn't UTF-8 used to be left out without a word.
func TestOldSubtitles(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "1\n00:00:01,000 --> 00:00:03,000\nZa\xbf\xf3\xb3\xe6\n\n")
	}))
	defer s.Close()
	h := &Hub{subs: map[string]*subJob{}}
	j, err := h.subtitleJob(&Play{on: &Plex{Connection{URL: s.URL, Trusted: true, Own: true}}, Subs: &Subtitles{URL: s.URL, Stream: -1, Lang: "pol"}})
	if err != nil {
		t.Fatal(err)
	}
	defer j.remove()
	all := []byte{}
	for done := false; !done; {
		var more []byte
		if more, done, err = j.next(t.Context(), len(all)); err != nil {
			t.Fatal(err)
		}
		all = append(all, more...)
	}
	if !strings.Contains(string(all), "Zażółć") {
		t.Errorf("%s", all)
	}
}
