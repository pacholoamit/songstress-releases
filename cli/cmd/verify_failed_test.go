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

// A container that is healthy (its own check reaches the server inside) while
// this machine gets no answer on the port: its log says all is well, so the
// report names the port and what usually holds it, and offers another port.
// Only a container that isn't healthy sends the person to its log.
func TestAHealthyServerThisMachineCantReachNamesThePort(t *testing.T) {
	unreachable := errors.New(`the server never answered /api/health: Get "http://127.0.0.1:8090/api/health": dial tcp 127.0.0.1:8090: connect: connection refused`)
	run := func(health string, answering bool, free int) string {
		return failedOutput(failedRun{err: unreachable, ps: ps, answering: answering, health: health, freePort: free,
			again: "songstress install --install-dir /srv/songstress", left: leftover{composeArgs: []string{"-f", "compose.yaml"}, madeDir: true}})
	}
	out := run("healthy", false, 8091)
	for _, want := range []string{
		"✗ Songstress is running and healthy, but this machine gets no answer from it at http://localhost:8090.\n",
		"  Usually another program holds port 8090, or a firewall or VPN client keeps connections to it from arriving.\n",
		"  next step: run it on another port: `songstress install --install-dir /srv/songstress --port 8091` (8091 is free)\n",
		"  running now:\n    NAME         STATUS\n    songstress   Up 2 minutes (healthy)\n",
		"  to stop it: cd /srv/songstress && docker compose -f compose.yaml down",
	} {
		mustSay(t, out, want)
	}
	mustNotSay(t, out, "log", "didn't finish")
	mustSay(t, run("healthy", false, 0), "  next step: run it on another port: `songstress install --install-dir /srv/songstress --port <another port>`\n")
	for _, c := range []struct {
		health    string
		answering bool
	}{{"unhealthy", false}, {"starting", false}, {"", false}, {"healthy", true}} {
		out := run(c.health, c.answering, 8091)
		mustSay(t, out, "  next step: its log says why: cd /srv/songstress && docker compose -f compose.yaml logs songstress\n")
		mustNotSay(t, out, "another port")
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
	mustSay(t, out, "  to fix it: Add :z.\n  next step:") // no command: nothing between
	mustSay(t, out, "  next step: fix it, then run this installer again: `songstress install --install-dir /srv/songstress`\n")
	out = run(&verify.LibraryError{Code: "permission", Reason: "r"})
	mustSay(t, out, "  next step: fix that, then re-run `songstress install --install-dir /srv/songstress`: it checks the folder again")
	if strings.Contains(out, "to fix it:") {
		t.Errorf("no check, no action line:\n%s", out)
	}
}

// A newer server's check says its command apart from the action: it is
// printed under the action on lines of its own, nothing glued to it, as the
// person copies it (two .env lines stay two lines).
func TestAFailedVerifyPrintsTheChecksCommandToCopy(t *testing.T) {
	run := func(lib *verify.LibraryError) string {
		return failedOutput(failedRun{err: lib, answering: true, again: "songstress install --install-dir /srv/songstress"})
	}
	out := run(&verify.LibraryError{Code: "rootless", Reason: "r", AfterFix: "restart",
		Action:  "Set these two lines in the .env file beside compose.yaml, then run docker compose up -d.",
		Command: "PUID=0\nPGID=0"})
	mustSay(t, out, "  to fix it: Set these two lines in the .env file beside compose.yaml, then run docker compose up -d.\n"+
		"PUID=0\nPGID=0\n  next step:")
	out = run(&verify.LibraryError{Code: "permission", Reason: "r", AfterFix: "check_again",
		Action:  "On your computer, let every user read your music folder and what is in it. That only adds read access.",
		Command: "chmod -R a+rX '/Users/ana/My Music'"})
	mustSay(t, out, "That only adds read access.\nchmod -R a+rX '/Users/ana/My Music'\n  next step:")
}
