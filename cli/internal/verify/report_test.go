package verify

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// An unreadable library comes back with the server's code and words, so the
// installer can say what to do next.
func TestAnUnreadableLibraryCarriesTheServersCodeAndWords(t *testing.T) {
	f := &fakeServer{heartbeat: time.Now(), instance: ownMusicServer,
		health: `{"ok":true,"library":false,"library_reason":"Songstress runs as user 1000 and can’t open the music folder.","library_code":"permission"}`}
	err := quick(f.start(t).URL).Run(context.Background(), short)
	var lib *LibraryError
	if !errors.As(err, &lib) {
		t.Fatalf("got %T %v, want a *LibraryError", err, err)
	}
	if lib.Code != "permission" || lib.Reason != "Songstress runs as user 1000 and can’t open the music folder." {
		t.Errorf("got %+v", lib)
	}
}

// Whether the web app answers at all: one look, no waiting.
func TestAnswering(t *testing.T) {
	up := (&fakeServer{}).start(t)
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(down.Close)
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	for base, want := range map[string]bool{up.URL: true, down.URL: false, gone.URL: false} {
		if got := (Stack{Base: base}).Answering(context.Background()); got != want {
			t.Errorf("%s: %v, want %v", base, got, want)
		}
	}
}
