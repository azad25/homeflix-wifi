package external

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
)

func parseFixture(t *testing.T, page, data string) discovery {
	t.Helper()
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse("https://media.example.org" + page)
	if err != nil {
		t.Fatal(err)
	}
	return scanHTML(doc, u)
}

func TestDiscoverPlayer(t *testing.T) {
	d := parseFixture(t, "/tv-series/watch/show?season=5&episode=6", `
 <meta property="og:title" content="Example Series">
 <meta property="og:description" content="Episode synopsis">
 <video poster="/poster.jpg"><track kind="subtitles" src="/track.bn.vtt" srclang="bn"><track kind="subtitles" src="https://other.org/no.vtt">
 <source src="https://media.example.org/server1/Season%2005/Show-S5E6-1080P.mp4">
 <source src="/server1/Season%2005/Show-S5E6-1080P.mp4">
 <source src="/second-720p.webm"></video>
 <a href="/server1/Season%2005/Show-S5E6-1080P.mp4">Download</a>
 <a href="/tv-series/watch/show?season=5&amp;episode=7">Next episode</a>
 <a href="/tv-series/watch/show?season=5&amp;episode=7">Next</a>
 <a href="/movies/film">Film</a>`)
	if len(d.Entries) != 2 || len(d.Pages) != 2 {
		t.Fatalf("%+v", d)
	}
	for _, e := range d.Entries {
		if len(e.Captions) != 1 || e.Captions[0].Language != "bn" || e.Season == nil || *e.Season != 5 || e.Episode == nil || *e.Episode != 6 || e.Description != "Episode synopsis" || e.PosterPath != "/poster.jpg" || e.Title != "Example Series" {
			t.Fatalf("%+v", e)
		}
	}
	if d.Entries[0].Quality != "1080P" || d.Entries[1].Quality != "720P" {
		t.Fatal(d.Entries)
	}
}
func TestDiscoveryBoundaries(t *testing.T) {
	for _, p := range []string{"https://other.org/", "//other.org/a", "/foo?key=secret", "/a?season=1&season=1", "/a?page=-1", "/foo?episode=1&", "/foo?episode=%31", "/a#b", "/../../foo"} {
		if validPage(p) {
			t.Error(p)
		}
	}
	d := parseFixture(t, "/movies", `
 <a href="//other.example/other.mp4">Other</a>
 <a href="https://a@media.example.org/video.mp4">Secret</a>
 <video src="https://media.example.org.evil.example/video.mp4"></video>
 <video src="/media/secret.mp4?token=private"></video>
 <script>const video="/not-a-verified-video.mp4"</script>
 <a href="/auth/signin">Login</a>
 <a href="/movies/t?token=private">Secret</a>`)
	if len(d.Entries)+len(d.Pages) != 0 {
		t.Fatal(d)
	}
}
func TestDiscoveryDirectory(t *testing.T) {
	var html strings.Builder
	html.WriteString(`<script type="application/ld+json">{"@type":"VideoObject","name":"First","contentUrl":"/first.mp4"}</script>`)
	for i := 0; i < 110; i++ {
		fmt.Fprintf(&html, `<a href="movie-%d.mp4">Movie %d</a>`, i, i)
	}
	d := parseFixture(t, "/videos/", html.String())
	if len(d.Entries) != 100 || !d.Limited || d.Entries[0].Title != "First" || d.Entries[1].Path != "/videos/movie-0.mp4" {
		t.Fatal("unexpected directory result")
	}
}
