package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pacholoamit/songstress-releases/cli/internal/deploy"
	"github.com/pacholoamit/songstress-releases/cli/internal/preflight/preflighttest"
)

// refusal is what Docker Desktop for Mac printed when it refused a mode-000
// music folder (internal/probe/testdata/docker_mount_refused.txt), about
// /srv/music, with reason in place of "permission denied"; exit 126.
func refusal(t *testing.T, reason string) preflighttest.Reply {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "internal", "probe", "testdata", "docker_mount_refused.txt"))
	if err != nil {
		t.Fatal(err)
	}
	out := strings.ReplaceAll(string(b), "/Volumes/Music/m000", "/srv/music")
	return preflighttest.Reply{Out: strings.Replace(out, "permission denied", reason, 1), Err: preflighttest.Exit(126)}
}

func mustNotSay(t *testing.T, out string, never ...string) {
	t.Helper()
	for _, n := range never {
		if strings.Contains(out, n) {
			t.Errorf("output says %q:\n%s", n, out)
		}
	}
}

// With --yes, a folder Docker refuses stops the install before a file is
// written, in the installer's own words: what happened, why it matters, and
// what to do, never Docker's usage hint, never that the install goes on.
func TestWithYesAFolderDockerCantOpenStopsTheInstall(t *testing.T) {
	r := newCheck(t, nil, refusal(t, "permission denied"))
	r.check.mac = true
	err := r.check.settle(&r.a)
	if !errors.Is(err, errFolderRefused) {
		t.Fatalf("settle: %v", err)
	}
	out := r.out.String()
	for _, want := range []string{
		"• Docker can't open your music folder.\n",
		"  Docker refused to open /srv/music for Songstress (it said: permission denied), so Songstress can't read anything in it, and can't start with it.\n",
		"  Let Docker read it by running this (it adds read access for every user on this machine, and removes none):\nchmod -R a+rX /srv/music\n",
		"  If it is in Desktop, Documents or Downloads, or on a removable drive, macOS may be keeping Docker out: open System Settings ▸ Privacy & Security, allow Docker under Files and Folders or Full Disk Access, then restart Docker Desktop.\n",
		"  Docker Desktop opens only the folders listed in its Settings ▸ Resources ▸ File sharing, and what is inside them: add this one there if it isn't.\n",
	} {
		mustSay(t, out, want)
	}
	mustNotSay(t, out, "Run 'docker", "could not run", "goes on", "Going on", "sudo", "can play", "can read")
	if r.script.Ran(probeCmd) != 1 || r.script.Ran("chmod") != 0 {
		t.Errorf("calls %q", r.script.Calls)
	}
	if !strings.Contains(err.Error(), "this run wrote nothing") {
		t.Errorf("error: %v", err)
	}

	// Someone else's folder needs sudo; off a Mac there is no macOS or Docker
	// Desktop line; a reason chmod can't fix gets no chmod.
	r = newCheck(t, nil, refusal(t, "permission denied"))
	r.check.owner = func(string) (int, bool) { return 501, true }
	_ = r.check.settle(&r.a)
	mustSay(t, r.out.String(), "removes none):\nsudo chmod -R a+rX /srv/music\n")
	mustNotSay(t, r.out.String(), "macOS", "File sharing")
	r = newCheck(t, nil, refusal(t, "operation not permitted"))
	r.check.mac = true
	_ = r.check.settle(&r.a)
	mustSay(t, r.out.String(), "(it said: operation not permitted)")
	mustSay(t, r.out.String(), "macOS may be keeping Docker out")
	mustNotSay(t, r.out.String(), "chmod")
}

// Asked, a folder Docker refuses gets the offers a folder Songstress isn't
// allowed to open gets: run chmod when the installer may, another folder,
// check again, or go on knowing Songstress can't start with it yet.
func TestAFolderDockerCantOpenGetsWhatNow(t *testing.T) {
	ask := &scriptedAsker{t: t, choices: []string{"Let every user on this machine read it"}}
	r := newCheck(t, ask, refusal(t, "permission denied"), answerLine(t, "ok.json"))
	r.settle(t)
	want := []string{"Let every user on this machine read it: run chmod -R a+rX /srv/music now (it adds read access for all of them, and removes none)",
		"Choose another music folder", "Check again (after you fix it yourself)",
		"Go on anyway: the install is written, but Songstress can't start until Docker can open the folder"}
	if strings.Join(ask.offered[0], "|") != strings.Join(want, "|") {
		t.Errorf("offered %q", ask.offered[0])
	}
	if r.script.Ran("chmod -R a+rX /srv/music") != 1 || r.script.Ran(probeCmd) != 2 {
		t.Errorf("calls %q", r.script.Calls)
	}
	mustSay(t, r.out.String(), "Songstress can read your music folder.")

	ask = &scriptedAsker{t: t, choices: []string{"Choose another music folder"}, folders: []string{"/srv/music2"}}
	r = newCheck(t, ask, refusal(t, "permission denied"), answerLine(t, "ok.json"))
	r.settle(t)
	if r.a.MusicDir != "/srv/music2" || r.script.Ran("-v /srv/music2:/music:ro ") != 1 {
		t.Errorf("another folder: %+v %q", r.a, r.script.Calls)
	}

	ask = &scriptedAsker{t: t, choices: []string{"Go on anyway"}}
	r = newCheck(t, ask, refusal(t, "permission denied"))
	r.check.owner = func(string) (int, bool) { return 501, true }
	r.settle(t)
	if strings.Contains(strings.Join(ask.offered[0], "|"), "chmod") {
		t.Errorf("chmod offered to someone who may not run it: %q", ask.offered[0])
	}
	mustSay(t, r.out.String(), "• Going on: the install is written next, and Songstress can't start until Docker can open the folder.")

	for _, dir := range []string{"/Users/ana", "/Volumes"} {
		ask = &scriptedAsker{t: t, choices: []string{"Go on anyway"}}
		r = newCheck(t, ask, refusal(t, "permission denied"))
		r.a.MusicDir = dir
		r.settle(t)
		if strings.Contains(strings.Join(ask.offered[0], "|"), "chmod") || strings.Contains(r.out.String(), "Let Docker read it") {
			t.Errorf("%s: chmod on a system folder: %q\n%s", dir, ask.offered[0], r.out.String())
		}
		mustSay(t, r.out.String(), dir+" is a system folder: the installer won't run chmod on it.")
	}
}

// Docker Desktop said "file exists", not "permission denied", for a folder it
// had open a minute before whose permissions now keep it out (on a Mac: mode
// 000 again just after a chmod let it in): chmod fixes it the same way.
func TestAFolderDockerOpenedBeforeGetsChmodToo(t *testing.T) {
	r := newCheck(t, nil, refusal(t, "file exists"))
	if err := r.check.settle(&r.a); !errors.Is(err, errFolderRefused) {
		t.Fatalf("settle: %v", err)
	}
	mustSay(t, r.out.String(), "(it said: file exists)")
	mustSay(t, r.out.String(), "  Let Docker read it by running this (it adds read access for every user on this machine, and removes none):\n"+
		"chmod -R a+rX /srv/music\n")

	ask := &scriptedAsker{t: t, choices: []string{"Let every user on this machine read it"}}
	r = newCheck(t, ask, refusal(t, "file exists"), answerLine(t, "ok.json"))
	r.settle(t)
	if r.script.Ran("chmod -R a+rX /srv/music") != 1 || r.script.Ran(probeCmd) != 2 {
		t.Errorf("calls %q", r.script.Calls)
	}
}

// Any other reason Docker couldn't start the check: the check could not run,
// in the daemon's own words, and the install goes on as before.
func TestACheckDockerCouldNotStartSaysWhy(t *testing.T) {
	r := newCheck(t, &scriptedAsker{t: t}, preflighttest.Reply{
		Out: "docker: Error response from daemon: failed to create task for container: OCI runtime create failed: cgroup: memory limit too low: unknown\n\nRun 'docker run --help' for more information",
		Err: preflighttest.Exit(125)})
	r.settle(t)
	mustSay(t, r.out.String(), "• The check of your music folder could not run: failed to create task for container: OCI runtime create failed: cgroup: memory limit too low: unknown. The install goes on.")
	mustNotSay(t, r.out.String(), "Run 'docker")
}

// Through the install: a folder Docker refuses, with --yes, stops before a
// file is written.
func TestAFolderDockerCantOpenWritesNothing(t *testing.T) {
	dir := t.TempDir()
	s := &preflighttest.Script{Rules: []preflighttest.Rule{
		{Contains: "image inspect", Replies: []preflighttest.Reply{{Out: "sha256:1"}}},
		{Contains: probeCmd, Replies: []preflighttest.Reply{refusal(t, "permission denied")}},
	}}
	var out strings.Builder
	r := &installRun{out: &out, run: s.Run, image: "songstress:pin", pinned: "songstress:pin"}
	a := deploy.Answers{InstallDir: dir, MusicDir: "/srv/music", PUID: 1000, PGID: 1000}
	if err := r.checkFolder(&a); !errors.Is(err, errFolderRefused) {
		t.Fatalf("checkFolder: %v", err)
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Errorf("written: %v", files)
	}
}
