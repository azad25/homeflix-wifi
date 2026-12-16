package screensaver

import (
	"math/rand"
	"strconv"
	"testing"
)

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

func TestInterleaveTakesTurnsAndSkipsEmptyLists(t *testing.T) {
	ispNew := []Item{it("isp:1", false), it("isp:2", false)}
	ispHot := []Item{it("isp:2", false), it("isp:3", false), it("isp:4", false)}
	arrivals := []Item{it("n1", true)}
	upcoming := []Item{it("u1", true), it("u2", true)}
	// One from each list per round; a title already shown (isp:2) is skipped.
	eq(t, keys(Interleave(10, ispNew, ispHot, arrivals, upcoming)),
		[]string{"isp:1", "isp:2", "n1", "u1", "isp:3", "u2", "isp:4"})
	eq(t, keys(Interleave(3, ispNew, ispHot, arrivals, upcoming)), []string{"isp:1", "isp:2", "n1"})
	// Without ISP titles the order is the same as Mix.
	a := []Item{it("n1", false), it("n2", true), it("n3", true)}
	u := []Item{it("u1", true), it("u2", false)}
	eq(t, keys(Interleave(10, nil, nil, a, u)), keys(Mix(a, u, 10)))
	if got := Interleave(5); got == nil || len(got) != 0 {
		t.Fatal("no lists must give an empty (non-nil) list")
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

func TestSpreadKeepsEveryListThroughTheRun(t *testing.T) {
	list := func(prefix string, n int) []Item {
		var out []Item
		for i := 0; i < n; i++ {
			out = append(out, Item{Key: prefix + strconv.Itoa(i), Title: prefix, BackdropURL: "/b"})
		}
		return out
	}
	big, small := list("big", 30), list("small", 3)
	got := Spread(100, rand.New(rand.NewSource(1)), big, small, append(list("big", 2), Item{Key: "bare", Title: "No art"}))
	if len(got) != 33 {
		t.Fatalf("len = %d, want 33 (duplicates and artless dropped)", len(got))
	}
	// The three small slides are spread out, not bunched at the start.
	var at []int
	for i, it := range got {
		if it.Title == "small" {
			at = append(at, i)
		}
	}
	if len(at) != 3 || at[0] > 8 || at[2] < 22 {
		t.Fatalf("small slides at %v", at)
	}
	// A limit samples both lists in proportion.
	part := Spread(11, nil, big, small)
	n := 0
	for _, it := range part {
		if it.Title == "small" {
			n++
		}
	}
	if len(part) != 11 || n != 1 || part[0].Key != "big0" {
		t.Fatalf("part = %+v", part)
	}
	// Two shuffles differ.
	a := Spread(30, rand.New(rand.NewSource(1)), big)
	b := Spread(30, rand.New(rand.NewSource(2)), big)
	same := true
	for i := range a {
		if a[i].Key != b[i].Key {
			same = false
		}
	}
	if same {
		t.Fatal("two shuffles gave the same order")
	}
	if len(Spread(0, nil, big)) != 0 {
		t.Fatal("limit 0")
	}
}
