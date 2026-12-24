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

const unreadable = `{"ok":true,"library":false,"library_reason":"Songstress can’t open the music folder.","library_code":"permission"}`

// The import's check (GET /api/songstress/imports/state, signed in) says what
// to do and what follows the fix, in the server's words: the installer keeps
// no table of codes.
func TestAnUnreadableLibraryCarriesTheServersCheck(t *testing.T) {
	f := &fakeServer{heartbeat: time.Now(), instance: ownMusicServer, health: unreadable,
		imports: `{"current":[{"library":"other","status":"done","check":{"code":"ok","facts":{"after_fix":"check_again"},"action":""}},` +
			`{"library":"main","status":"unreadable","check":{"code":"permission","headline":"h","sentence":"s",` +
			`"action":"On your server, run: sudo chmod -R a+rX /srv/music.","facts":{"after_fix":"check_again"}}}],"history":[]}`}
	err := quick(f.start(t).URL).Run(context.Background(), short)
	var lib *LibraryError
	if !errors.As(err, &lib) {
		t.Fatalf("got %v", err)
	}
	if lib.Action != "On your server, run: sudo chmod -R a+rX /srv/music." || lib.AfterFix != "check_again" || lib.Command != "" {
		t.Errorf("got %+v", lib)
	}
	f.imports = `{"current":[{"library":"main","status":"unreadable","check":{"code":"selinux","action":"Add :z.","facts":{"after_fix":"restart"}}}]}`
	_ = errors.As(quick(f.start(t).URL).Run(context.Background(), short), &lib)
	if lib.Action != "Add :z." || lib.AfterFix != "restart" {
		t.Errorf("restart: %+v", lib)
	}
	// A newer server says the command apart from the action: its exact line,
	// two .env lines as one value with a line break.
	f.imports = `{"current":[{"library":"main","status":"unreadable","check":{"code":"rootless",` +
		`"action":"Set these two lines in the .env file beside compose.yaml, then run docker compose up -d.",` +
		`"command":"PUID=0\nPGID=0","facts":{"after_fix":"restart"}}}]}`
	_ = errors.As(quick(f.start(t).URL).Run(context.Background(), short), &lib)
	if lib.Command != "PUID=0\nPGID=0" || lib.Action != "Set these two lines in the .env file beside compose.yaml, then run docker compose up -d." {
		t.Errorf("command: %+v", lib)
	}
}

// A server before the check (no route, or no check in it yet), or an answer
// that can't be read, leaves the next step to the installer's own sentence.
func TestNoCheckLeavesTheLibraryErrorAsItWas(t *testing.T) {
	for name, imports := range map[string]string{
		"no route":     "",
		"no check yet": `{"current":[{"library":"main","status":"counting","check":null}]}`,
		"an older row": `{"current":[{"library":"main","status":"unreadable"}]}`,
		"not JSON":     `<html>`,
		"no after_fix": `{"current":[{"library":"main","status":"unreadable","check":{"code":"permission","action":"x","facts":{}}}]}`,
	} {
		f := &fakeServer{heartbeat: time.Now(), instance: ownMusicServer, health: unreadable, imports: imports}
		var lib *LibraryError
		if !errors.As(quick(f.start(t).URL).Run(context.Background(), short), &lib) {
			t.Fatalf("%s: not a LibraryError", name)
		}
		if lib.Action != "" || lib.Command != "" || lib.AfterFix != "" || lib.Code != "permission" {
			t.Errorf("%s: %+v", name, lib)
		}
	}
}
