package screensaver

import "testing"

func it(key string, video bool) Item {
	i := Item{Key: key, Title: key, BackdropURL: "/b/" + key}
	if video {
		i.VideoURL = "/v/" + key
	}
	return i
}

func keys(l []Item) []string {
	var out []string
	for _, i := range l {
		out = append(out, i.Key)
	}
	return out
}

func eq(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestMixInterleavesNewFirstAndVideosFirst(t *testing.T) {
	arrivals := []Item{it("n1", false), it("n2", true), it("n3", true)}
	upcoming := []Item{it("u1", true), it("u2", false)}
	eq(t, keys(Mix(arrivals, upcoming, 10)), []string{"n2", "u1", "n3", "u2", "n1"})
}

func TestMixLimitsDedupesAndDropsArtlessSlides(t *testing.T) {
	bare := Item{Key: "bare", Title: "No art"}
	untitled := Item{Key: "untitled", VideoURL: "/v/x"}
	got := Mix([]Item{it("a", true), it("a", true), bare, untitled}, []Item{it("b", true), it("c", true)}, 3)
	eq(t, keys(got), []string{"a", "b", "c"})
	for _, g := range got {
		if g.Genres == nil {
			t.Fatalf("genres should be an empty list, not null, for %s", g.Key)
		}
	}
	if len(Mix(nil, nil, 5)) != 0 || Mix([]Item{it("a", true)}, nil, 0) == nil {
		t.Fatal("empty input or zero limit must give an empty (non-nil) list")
	}
}

func TestHighlightSkipsStudioCards(t *testing.T) {
	if s, l := Highlight(150); s != 12 || l != 30 {
		t.Fatalf("2.5 min trailer: got start %v len %v", s, l)
	}
	if s, l := Highlight(50); s != 6 || l != 30 {
		t.Fatalf("50 s trailer: got start %v len %v", s, l)
	}
	if s, l := Highlight(25); s != 0 || l != 0 {
		t.Fatalf("short clip plays whole: got %v %v", s, l)
	}
	if s, l := Highlight(0); s != 0 || l != 0 {
		t.Fatalf("unknown duration plays whole: got %v %v", s, l)
	}
}
