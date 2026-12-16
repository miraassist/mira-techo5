package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testLoader(waits *[]time.Duration) loader {
	return loader{client: http.DefaultClient, sleep: func(_ context.Context, d time.Duration) error {
		*waits = append(*waits, d)
		return nil
	}}
}

// A 503 and a 429 are tried again, with 2 s, then what Retry-After names; a picture comes on the third.
func TestPictureRetriesARetryableError(t *testing.T) {
	n := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n++
		switch n {
		case 1:
			w.WriteHeader(http.StatusServiceUnavailable)
		case 2:
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.Write([]byte("jpeg"))
		}
	}))
	defer srv.Close()
	var waits []time.Duration
	l := testLoader(&waits)
	l.client = srv.Client()
	b, err := l.load(context.Background(), srv.URL+"/p.jpg")
	if err != nil || string(b) != "jpeg" || n != 3 {
		t.Fatalf("load = %q, %v after %d", b, err, n)
	}
	if len(waits) != 2 || waits[0] != 2*time.Second || waits[1] != 7*time.Second {
		t.Errorf("waits %v", waits)
	}
}

// A 404 ends at once; a server that keeps failing gives up after three tries, naming them.
func TestPictureFatalErrorsAndTheBound(t *testing.T) {
	for status, wantTries := range map[int]int{http.StatusNotFound: 1, http.StatusBadGateway: 3} {
		n := 0
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			n++
			w.WriteHeader(status)
		}))
		var waits []time.Duration
		l := testLoader(&waits)
		l.client = srv.Client()
		_, err := l.load(context.Background(), srv.URL+"/p.jpg")
		srv.Close()
		if err == nil || n != wantTries || !strings.Contains(err.Error(), "tries") {
			t.Errorf("%d: %v after %d tries", status, err, n)
		}
	}
	var waits []time.Duration
	if _, err := testLoader(&waits).load(context.Background(), "file:///etc/passwd"); err == nil || len(waits) != 0 {
		t.Errorf("an address neither http nor https: %v", err)
	}
}

// An http address loads too, as a Mealie in the LAN gives one.
func TestPictureOverHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("webp"))
	}))
	defer srv.Close()
	var waits []time.Duration
	b, err := testLoader(&waits).load(context.Background(), srv.URL+"/api/media/recipes/1/images/min-original.webp")
	if err != nil || string(b) != "webp" {
		t.Errorf("load = %q, %v", b, err)
	}
}

// A picture larger than the device keeps is refused, not tried again.
func TestPictureTooLarge(t *testing.T) {
	n := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n++
		w.Write(make([]byte, maxPicture+1))
	}))
	defer srv.Close()
	var waits []time.Duration
	l := testLoader(&waits)
	l.client = srv.Client()
	if _, err := l.load(context.Background(), srv.URL+"/p.jpg"); err == nil || n != 1 {
		t.Errorf("%v after %d", err, n)
	}
}
