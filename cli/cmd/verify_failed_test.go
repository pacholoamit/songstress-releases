package cmd

import (
	"errors"
	"strings"
	"testing"

	"github.com/pacholoamit/songstress-releases/cli/internal/deploy"
	"github.com/pacholoamit/songstress-releases/cli/internal/verify"
)

func failedOutput(f failedRun) string {
	a := deploy.Answers{InstallDir: "/srv/songstress", MusicDir: "/srv/music", Port: 8090}
	f.left.dir = a.InstallDir
	var out strings.Builder
	printVerifyFailed(&out, a, f)
	return out.String()
}

const ps = "NAME         STATUS\nsongstress   Up 2 minutes (healthy)"

// A library Songstress can't read: the server's own words, the one next
// step, what runs and still works, and how to stop or undo.
func TestAFailedVerifyIsNotAWall(t *testing.T) {
	out := failedOutput(failedRun{
		err: &verify.LibraryError{Code: "permission", Reason: "Songstress runs as user 1000 and can’t open the music folder."},
		ps:  ps, answering: true, lan: "192.168.1.20", left: leftover{composeArgs: []string{"-f", "compose.yaml"}, madeDir: true},
		again: "songstress install --install-dir /srv/songstress",
	})
	for _, want := range []string{
		"✗ Songstress is running, but it can't read your music folder yet.",
		"  Songstress says: Songstress runs as user 1000 and can’t open the music folder.",
		"  next step: fix that, then re-run `songstress install --install-dir /srv/songstress`: it checks the folder again before it starts Songstress, and offers what it can fix itself",
		"  running now:\n    NAME         STATUS\n    songstress   Up 2 minutes (healthy)",
		"  still works: the web app at http://localhost:8090 (from another device: http://192.168.1.20:8090)",
		"  its log: cd /srv/songstress && docker compose -f compose.yaml logs songstress",
		"  to stop it: cd /srv/songstress && docker compose -f compose.yaml down (your data stays in /srv/songstress/data)",
		"  to remove it: stop it, then delete /srv/songstress",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
}

// Anything else: what went wrong, and its log as the next step. A re-run is
// undone from previous/. A web app that doesn't answer is said.
func TestAFailedVerifyOfAnotherKind(t *testing.T) {
	out := failedOutput(failedRun{
		err: errors.New("the worker never reported in: no heartbeat yet"), ps: "", answering: false,
		again: "songstress install", left: leftover{composeArgs: []string{"-f", "compose.yaml"}, rerun: true},
	})
	for _, want := range []string{
		"✗ The install didn't finish: the worker never reported in: no heartbeat yet",
		"  next step: its log says why: cd /srv/songstress && docker compose -f compose.yaml logs songstress",
		"  running now: nothing docker compose lists",
		"  the web app doesn't answer at http://localhost:8090",
		"  to undo this run: the files it replaced are in /srv/songstress/previous (README, \"Rolling back\")",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Songstress says") || strings.Contains(out, "its log: ") {
		t.Errorf("said too much:\n%s", out)
	}
	// An old server's unreadable library has no words of its own.
	out = failedOutput(failedRun{err: &verify.LibraryError{}, answering: true, again: "songstress install"})
	if strings.Contains(out, "Songstress says") || !strings.Contains(out, "can't read your music folder yet") {
		t.Errorf("an old server's library:\n%s", out)
	}
}

// The next step follows the server's check: its action, then Check again in
// Songstress when that sees the fix, or this installer again when Songstress
// must start again. Without a check, today's sentence.
func TestAFailedVerifyFollowsTheServersCheck(t *testing.T) {
	run := func(lib *verify.LibraryError) string {
		return failedOutput(failedRun{err: lib, answering: true, again: "songstress install --install-dir /srv/songstress"})
	}
	out := run(&verify.LibraryError{Code: "permission", Reason: "r", Action: "On your server, run: sudo chmod -R a+rX /srv/music.",
		AfterFix: "check_again"})
	mustSay(t, out, "  to fix it: On your server, run: sudo chmod -R a+rX /srv/music.\n")
	mustSay(t, out, "  next step: fix it, then press Check again in Songstress (setup, or Manage ▸ Library): no re-run needed\n")
	out = run(&verify.LibraryError{Code: "selinux", Reason: "r", Action: "Add :z.", AfterFix: "restart"})
	mustSay(t, out, "  to fix it: Add :z.\n")
	mustSay(t, out, "  next step: fix it, then run this installer again: `songstress install --install-dir /srv/songstress`\n")
	out = run(&verify.LibraryError{Code: "permission", Reason: "r"})
	mustSay(t, out, "  next step: fix that, then re-run `songstress install --install-dir /srv/songstress`: it checks the folder again")
	if strings.Contains(out, "to fix it:") {
		t.Errorf("no check, no action line:\n%s", out)
	}
}
