// Package verify decides whether a fresh or re-run install actually works, the
// way a person using it would notice: the server answers, the worker is alive
// (its heartbeat is fresh), and the server is its own music server, reading
// your library. A bare /api/health said "up" for installs whose worker never
// got past its boot.
package verify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Stack is one running Songstress, reached on Base (e.g. http://127.0.0.1:8090)
// as its datastore superuser.
type Stack struct {
	Base            string
	Email, Password string
	Client          *http.Client
	// Every is the polling interval (default 2s).
	Every time.Duration
	// Say reports progress lines; nil is silent.
	Say func(string)
}

// Budget bounds each wait. Zero values take the defaults.
type Budget struct {
	Health, Worker, Music time.Duration
}

func (b Budget) or() Budget {
	def := func(d, v time.Duration) time.Duration {
		if d == 0 {
			return v
		}
		return d
	}
	return Budget{def(b.Health, 2*time.Minute), def(b.Worker, 3*time.Minute), def(b.Music, 2*time.Minute)}
}

// HeartbeatMaxAge is how old the worker's last heartbeat may be (it beats every
// ~15s; the server's own watchdog calls 60s "down").
const HeartbeatMaxAge = 60 * time.Second

// Run checks, in order: /api/health, a fresh worker heartbeat, the music
// server, and that it can read the library.
func (s Stack) Run(ctx context.Context, b Budget) error {
	b = b.or()
	if s.Client == nil {
		s.Client = &http.Client{Timeout: 10 * time.Second}
	}
	if s.Every == 0 {
		s.Every = 2 * time.Second
	}
	s.say("Waiting for the server…")
	if err := s.until(ctx, b.Health, s.healthy); err != nil {
		return fmt.Errorf("the server never answered /api/health: %w", err)
	}
	token, err := s.superuser(ctx)
	if err != nil {
		return err
	}
	s.say("Waiting for the worker's first heartbeat…")
	if err := s.until(ctx, b.Worker, func(ctx context.Context) error { return s.workerFresh(ctx, token) }); err != nil {
		return fmt.Errorf("the worker never reported in: %w", err)
	}
	s.say("Checking the music server…")
	if err := s.until(ctx, b.Music, s.musicServer); err != nil {
		return err
	}
	s.say("Checking it can read your library…")
	err = s.until(ctx, b.Music, s.library)
	var lib *LibraryError
	if errors.As(err, &lib) {
		s.readCheck(ctx, token, lib)
	}
	return err
}

func (s Stack) say(line string) {
	if s.Say != nil {
		s.Say(line)
	}
}

// until retries check every s.Every until it returns nil or `limit` passes;
// the last error explains the timeout.
func (s Stack) until(ctx context.Context, limit time.Duration, check func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var last error
	for {
		err := check(ctx)
		if err == nil {
			return nil
		}
		var final *finalError
		if errors.As(err, &final) {
			return final.err
		}
		// A request cut off by the deadline says nothing new; report the last
		// real answer instead ("no heartbeat yet", not "context deadline").
		if ctx.Err() == nil || last == nil {
			last = err
		}
		select {
		case <-ctx.Done():
			return last
		case <-time.After(s.Every):
		}
	}
}

// finalError stops `until` early: retrying can't change the answer.
type finalError struct{ err error }

func (f *finalError) Error() string { return f.err.Error() }

func (s Stack) healthy(ctx context.Context) error {
	code, _, err := s.do(ctx, http.MethodGet, "/api/health", "", nil)
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("HTTP %d", code)
	}
	return nil
}

func (s Stack) superuser(ctx context.Context) (string, error) {
	body := map[string]string{"identity": s.Email, "password": s.Password}
	code, raw, err := s.do(ctx, http.MethodPost, "/api/collections/_superusers/auth-with-password", "", body)
	if err != nil {
		return "", err
	}
	var out struct {
		Token string `json:"token"`
	}
	if code != http.StatusOK || json.Unmarshal(raw, &out) != nil || out.Token == "" {
		return "", fmt.Errorf("couldn't sign in as the datastore superuser %s (HTTP %d) — is SONGSTRESS_ADMIN_PASSWORD in .env the one the server was first started with?", s.Email, code)
	}
	return out.Token, nil
}

func (s Stack) workerFresh(ctx context.Context, token string) error {
	q := url.Values{"sort": {"created"}, "perPage": {"1"}}
	code, raw, err := s.do(ctx, http.MethodGet, "/api/collections/worker_status/records?"+q.Encode(), token, nil)
	if err != nil {
		return err
	}
	var list struct {
		Items []struct {
			LastSeen string `json:"last_seen"`
		} `json:"items"`
	}
	if code != http.StatusOK || json.Unmarshal(raw, &list) != nil {
		return fmt.Errorf("worker_status: HTTP %d", code)
	}
	if len(list.Items) == 0 {
		return errors.New("no heartbeat yet")
	}
	seen, err := parseTime(list.Items[0].LastSeen)
	if err != nil {
		return err
	}
	if age := time.Since(seen); age > HeartbeatMaxAge {
		return fmt.Errorf("last heartbeat %s ago", age.Round(time.Second))
	}
	return nil
}

// parseTime reads PocketBase datetimes ("2026-10-22 00:52:25.316Z") and RFC 3339.
func parseTime(v string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02 15:04:05.999Z07:00", time.RFC3339Nano} {
		if t, err := time.Parse(layout, v); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unreadable heartbeat time %q", v)
}

// MusicAPI is the music API this installer's stack needs: a server that is
// its own music server, with no other one beside it.
const MusicAPI = 2

// musicServer reads /api/songstress/instance's musicApi. An image from before
// Songstress became its own music server has none, and with no music server
// beside it in this stack it could never play a song: that is final.
func (s Stack) musicServer(ctx context.Context) error {
	code, raw, err := s.do(ctx, http.MethodGet, "/api/songstress/instance", "", nil)
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("/api/songstress/instance: HTTP %d", code)
	}
	var instance struct {
		MusicAPI *int `json:"musicApi"`
	}
	if err := json.Unmarshal(raw, &instance); err != nil {
		return fmt.Errorf("/api/songstress/instance: %w", err)
	}
	if instance.MusicAPI == nil || *instance.MusicAPI < MusicAPI {
		return &finalError{errors.New("this Songstress image is from before Songstress became its own music server, " +
			"and this installer no longer sets up a separate one: install a newer image")}
	}
	return nil
}

// library waits for /api/songstress/health to have read the library roots
// (null until its watchdog's first look). A library it can't read stays
// unreadable until the operator fixes it: that is final, with the server's
// own words for why.
func (s Stack) library(ctx context.Context) error {
	code, raw, err := s.do(ctx, http.MethodGet, "/api/songstress/health", "", nil)
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("/api/songstress/health: HTTP %d", code)
	}
	var h struct {
		Library *bool  `json:"library"`
		Reason  string `json:"library_reason"`
		Code    string `json:"library_code"`
	}
	if err := json.Unmarshal(raw, &h); err != nil {
		return fmt.Errorf("/api/songstress/health: %w", err)
	}
	switch {
	case h.Library == nil:
		return errors.New("the server hasn't looked at the library yet")
	case !*h.Library:
		return &finalError{&LibraryError{Code: h.Code, Reason: h.Reason}}
	}
	return nil
}

// LibraryError is a library the server can't read, in its own words: Reason
// is the sentence it says why with (without this machine's paths), Code its
// fixed code (missing, permission, selinux, …; "" from servers before it).
// Action and AfterFix are the import's check, when the server has one: the
// one thing to do, and what follows the fix ("check_again": Check again in
// Songstress sees it; "restart": Songstress must start again). Both "" when
// it has none. Command is the action's exact line to run or type, which a
// newer server says apart from it ("" when it has none, or says it inside).
type LibraryError struct {
	Code, Reason              string
	Action, Command, AfterFix string
}

// readCheck fills lib's Action and AfterFix from the check the server keeps
// with the music folder's import (GET /api/songstress/imports/state, an
// admin's): the first library whose import ended unreadable or empty. One
// look; a server without the route or the check, or an answer it can't read,
// leaves lib as it is.
func (s Stack) readCheck(ctx context.Context, token string, lib *LibraryError) {
	code, raw, err := s.do(ctx, http.MethodGet, "/api/songstress/imports/state", token, nil)
	if err != nil || code != http.StatusOK {
		return
	}
	var state struct {
		Current []struct {
			Status string `json:"status"`
			Check  *struct {
				Code    string `json:"code"`
				Action  string `json:"action"`
				Command string `json:"command"`
				Facts   struct {
					AfterFix string `json:"after_fix"`
				} `json:"facts"`
			} `json:"check"`
		} `json:"current"`
	}
	if json.Unmarshal(raw, &state) != nil {
		return
	}
	for _, imp := range state.Current {
		c := imp.Check
		if c == nil || c.Code == "" || c.Code == "ok" || (imp.Status != "unreadable" && imp.Status != "empty") {
			continue
		}
		if c.Facts.AfterFix == "check_again" || c.Facts.AfterFix == "restart" {
			lib.Action, lib.Command, lib.AfterFix = c.Action, c.Command, c.Facts.AfterFix
		}
		return
	}
}

func (e *LibraryError) Error() string {
	reason := e.Reason
	if reason == "" {
		reason = "it can't read the music folder"
	}
	return fmt.Sprintf("Songstress can't read your library: %s — check that the music folder exists and the containers' user (PUID/PGID) can read it", reason)
}

// Answering reports whether the server answers /api/health now: one look,
// no waiting.
func (s Stack) Answering(ctx context.Context) bool {
	if s.Client == nil {
		s.Client = &http.Client{Timeout: 5 * time.Second}
	}
	code, _, err := s.do(ctx, http.MethodGet, "/api/health", "", nil)
	return err == nil && code == http.StatusOK
}

func (s Stack) do(ctx context.Context, method, path, token string, body any) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(s.Base, "/")+path, reader)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	resp, err := s.Client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, raw, err
}
