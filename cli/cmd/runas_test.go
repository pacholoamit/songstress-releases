package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pacholoamit/songstress-releases/cli/internal/deploy"
)

func changedOnly(names ...string) func(string) bool {
	return func(name string) bool {
		for _, n := range names {
			if n == name {
				return true
			}
		}
		return false
	}
}

// Who Songstress runs as: this run's --puid/--pgid; else a PUID/PGID the
// person wrote in .env themselves; else the one chosen before, which the lock
// keeps (user 0 too: rootless Docker's "you"); else what the answers already
// hold, as before.
func TestRunAsPrecedence(t *testing.T) {
	chosenRoot := deploy.Existing{HasLock: true, Lock: deploy.Lock{Answers: deploy.Answers{PUID: 0, PGID: 0, RunAs: true}},
		Env: map[string]string{"PUID": "0", "PGID": "0"}}
	edited := deploy.Existing{HasLock: true, Lock: deploy.Lock{Answers: deploy.Answers{PUID: 1000, PGID: 1000}},
		Env: map[string]string{"PUID": "1001", "PGID": "1001"}}
	cases := []struct {
		name               string
		prev               deploy.Existing
		flags              installFlags
		changed            []string
		wantUID, wantGID   int
		wantChosen         bool
		answersUID, answer int
	}{
		{"nothing chosen", deploy.Existing{}, installFlags{}, nil, 501, 20, false, 501, 20},
		{"both flags", deploy.Existing{}, installFlags{PUID: 1001, PGID: 1002}, []string{"puid", "pgid"}, 1001, 1002, true, 501, 20},
		{"--puid alone", deploy.Existing{}, installFlags{PUID: 0}, []string{"puid"}, 0, 20, true, 501, 20},
		{"kept by the lock, user 0 included", chosenRoot, installFlags{}, nil, 0, 0, true, 1000, 1000},
		{"a hand edit of .env", edited, installFlags{}, nil, 1001, 1001, true, 1000, 1000},
		{"a flag beats the hand edit", edited, installFlags{PGID: 2000}, []string{"pgid"}, 1001, 2000, true, 1000, 1000},
	}
	for _, c := range cases {
		a := deploy.Answers{PUID: c.answersUID, PGID: c.answer}
		if err := runAs(&a, c.flags, c.prev, changedOnly(c.changed...)); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if a.PUID != c.wantUID || a.PGID != c.wantGID || a.RunAs != c.wantChosen {
			t.Errorf("%s: %d:%d chosen %v, want %d:%d chosen %v", c.name, a.PUID, a.PGID, a.RunAs, c.wantUID, c.wantGID, c.wantChosen)
		}
	}
	a := deploy.Answers{}
	if err := runAs(&a, installFlags{PUID: -1}, deploy.Existing{}, changedOnly("puid")); err == nil ||
		!strings.Contains(err.Error(), "--puid") {
		t.Errorf("a negative id must be refused: %v", err)
	}
}

// The lock keeps the choice, so `songstress install --yes` alone runs as the
// same user next time.
func TestTheRunUserIsKeptInTheLock(t *testing.T) {
	dir := t.TempDir()
	a := deploy.Answers{InstallDir: dir, MusicDir: "/srv/music", PUID: 0, PGID: 0, RunAs: true}
	if err := deploy.WriteLock(dir, newLock(deploy.Existing{}, a, deploy.Manifest{})); err != nil {
		t.Fatal(err)
	}
	prev, err := deploy.LoadExisting(dir)
	if err != nil {
		t.Fatal(err)
	}
	next := deploy.Answers{PUID: 1000, PGID: 1000}
	carryOver(&next, prev, true)
	if err := runAs(&next, installFlags{}, prev, changedOnly()); err != nil {
		t.Fatal(err)
	}
	if next.PUID != 0 || next.PGID != 0 || !next.RunAs {
		t.Fatalf("a re-run lost the chosen run user: %d:%d chosen %v", next.PUID, next.PGID, next.RunAs)
	}
}

// The summary names a chosen run user and how to change it.
func TestTheSummaryNamesAChosenRunUser(t *testing.T) {
	a := deploy.Answers{InstallDir: "/srv/songstress", MusicDir: "/srv/music", Port: 8090, VoicePort: 8093,
		AdminEmail: "me@x.y", PUID: 1001, PGID: 1001, RunAs: true}
	var out strings.Builder
	printSummary(&out, a, outcome{})
	if !strings.Contains(out.String(), "runs as user 1001, group 1001 — a re-run keeps it; change it with --puid and --pgid") {
		t.Errorf("summary:\n%s", out.String())
	}
	a.RunAs = false
	out.Reset()
	printSummary(&out, a, outcome{})
	if strings.Contains(out.String(), "runs as user") {
		t.Errorf("a run user nobody chose isn't news:\n%s", out.String())
	}
}

// Run as someone else without root, the installer can't hand data/ to them:
// a data/ of its own is fine, as the container's start (root inside it) gives
// the datastore to the user it runs as; in rootless Docker, the installing
// user's data/ is already the container's root's. Anyone else's is refused.
func TestDataOfTheInstallingUserIsFineForAnotherRunUser(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can chown anything")
	}
	root := t.TempDir()
	if err := ensureDir(root, "data", os.Getuid()+1, os.Getgid()+1); err != nil {
		t.Fatalf("the installing user's own data/: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "data")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		owner, group, uid, gid, self int
		ok                           bool
	}{
		{1000, 1000, 1000, 1000, 1000, true},
		{1001, 1001, 1001, 1001, 1000, true},
		{1000, 1000, 1001, 1001, 1000, true},
		{2000, 2000, 1001, 1001, 1000, false},
		{1001, 2000, 1001, 1001, 1000, false},
	} {
		if got := dataDirUsable(c.owner, c.group, c.uid, c.gid, c.self); got != c.ok {
			t.Errorf("data/ of %d:%d for %d:%d, installing as %d: %v, want %v", c.owner, c.group, c.uid, c.gid, c.self, got, c.ok)
		}
	}
}
