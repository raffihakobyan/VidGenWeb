package sources

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSearxngParse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("format") != "json" {
			t.Errorf("format=%s", r.URL.Query().Get("format"))
		}
		w.Write([]byte(`{"results":[{"title":"Cat","url":"http://x/page","thumbnail":"http://x/t.jpg","img_src":"http://x/cat.jpg"}]}`))
	}))
	defer srv.Close()
	p, _ := Get("searxng")
	hits, err := p.Search(context.Background(), srv.URL, "cat", "", 5)
	if err != nil || len(hits) != 1 || hits[0].URL != "http://x/cat.jpg" {
		t.Fatalf("hits=%+v err=%v", hits, err)
	}
}

func TestOpenverseParse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"results":[{"title":"Dog","url":"http://x/dog.jpg","thumbnail":"http://x/t.jpg","creator":"Ann","license":"by","width":800,"height":600}]}`))
	}))
	defer srv.Close()
	p, _ := Get("openverse")
	hits, err := p.Search(context.Background(), srv.URL, "dog", "by", 5)
	if err != nil || len(hits) != 1 {
		t.Fatalf("hits=%+v err=%v", hits, err)
	}
	h := hits[0]
	if h.Author != "Ann" || h.License != "by" || h.Width != 800 {
		t.Fatalf("hit=%+v", h)
	}
}

func TestWikimediaParse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"query":{"pages":{"1":{"title":"File:Bird.jpg","imageinfo":[{"url":"http://x/bird.jpg","user":"Bob","width":1024,"height":768,"extmetadata":{"LicenseShortName":{"value":"<b>CC-BY</b>"}}}]}}}}`))
	}))
	defer srv.Close()
	p, _ := Get("wikimedia")
	hits, err := p.Search(context.Background(), srv.URL, "bird", "", 5)
	if err != nil || len(hits) != 1 {
		t.Fatalf("hits=%+v err=%v", hits, err)
	}
	h := hits[0]
	if h.License != "CC-BY" || h.Author != "Bob" {
		t.Fatalf("hit=%+v", h)
	}
}

func TestRegistry(t *testing.T) {
	if len(List()) != 3 {
		t.Fatalf("плагинов %d", len(List()))
	}
	if _, ok := Get("nope"); ok {
		t.Fatal("неизвестный источник")
	}
}
