package services

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type exactTransport func(*http.Request) (*http.Response, error)

func (f exactTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestExactSubtitleDownload(t *testing.T) {
	calls := 0
	api := NewOpenSubtitlesService()
	api.apiKey = "test-only"
	api.client.Transport = exactTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		body := ""
		switch r.URL.Path {
		case "/api/v1/subtitles":
			q := r.URL.Query()
			if q.Get("moviehash") != "0000000000001234" || q.Get("query") != "" {
				t.Fatal(q)
			}
			body = `{"data":[
   {"attributes":{"language":"en","download_count":900,"files":[{"file_id":1}]}},
   {"attributes":{"language":"en","moviehash_match":true,"machine_translated":true,"download_count":800,"files":[{"file_id":2}]}},
   {"attributes":{"language":"en","moviehash_match":true,"download_count":700,"files":[{"file_id":3},{"file_id":4}]}},
   {"attributes":{"language":"en","moviehash_match":true,"files":[{"file_id":5}]}}]}`
		case "/api/v1/download":
			data, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(data), `"file_id":5`) {
				t.Fatal(string(data))
			}
			body = `{"link":"https://dl.opensubtitles.com/example.srt"}`
		case "/example.srt":
			if r.Header.Get("Api-Key") != "" {
				t.Fatal("key leaked")
			}
			body = "1\n00:00:01,000 --> 00:00:02,000\nTest\n"
		default:
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	data, err := api.ExactSubtitle(context.Background(), "0000000000001234", "bn")
	if err != nil || len(data) != 0 || calls != 1 {
		t.Fatal("unexpected download", calls, err)
	}
	data, err = api.ExactSubtitle(context.Background(), "0000000000001234", "en")
	if err != nil || !strings.Contains(string(data), "Test") || calls != 4 {
		t.Fatal("exact download", calls, err)
	}
}
