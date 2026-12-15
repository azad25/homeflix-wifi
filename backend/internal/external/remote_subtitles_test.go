package external

import "testing"

func TestShiftVTT(t *testing.T) {
	in := []byte("WEBVTT\n\n00:00:01.000 --> 00:00:02.500\nHi\n")
	got := string(shiftVTT(in, 1500))
	if got != "WEBVTT\n\n00:00:02.500 --> 00:00:04.000\nHi\n" {
		t.Fatalf("later: %q", got)
	}
	got = string(shiftVTT(in, -2000))
	if got != "WEBVTT\n\n00:00:00.000 --> 00:00:00.500\nHi\n" {
		t.Fatalf("earlier: %q", got)
	}
	if !hasLanguage([]EmbeddedTrack{{Language: "eng"}}, "en") || hasLanguage([]EmbeddedTrack{{Language: "fre"}}, "en") {
		t.Fatal("language match")
	}
}
