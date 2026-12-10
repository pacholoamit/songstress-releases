package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pacholoamit/songstress-releases/cli/internal/deploy"
	"github.com/pacholoamit/songstress-releases/cli/internal/preflight/preflighttest"
)

const probeCmd = "songstress-library-access"

// answerLine is a real probe line from internal/probe/testdata.
func answerLine(t *testing.T, name string) preflighttest.Reply {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "internal", "probe", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var e error
	if name != "ok.json" && name != "cli_readable.json" {
		e = preflighttest.Exit(1)
	}
	return preflighttest.Reply{Out: strings.TrimSpace(string(b)), Err: e}
}

// scriptedAsker answers the check's questions: each choice is the start of
// the option to pick.
type scriptedAsker struct {
	t       *testing.T
	choices []string
	folders []string
	offered [][]string
}

func (s *scriptedAsker) choose(_ string, options []string) (int, error) {
	s.offered = append(s.offered, options)
	if len(s.choices) == 0 {
		s.t.Fatalf("asked once more than scripted: %q", options)
	}
	want := s.choices[0]
	s.choices = s.choices[1:]
	for i, o := range options {
		if strings.HasPrefix(o, want) {
			return i, nil
		}
	}
	return 0, fmt.Errorf("no option %q among %q", want, options)
}

func (s *scriptedAsker) folder(string) (string, error) {
	f := s.folders[0]
	s.folders = s.folders[1:]
	return f, nil
}

type checkRun struct {
	out    strings.Builder
	script *preflighttest.Script
	check  *folderCheck
	a      deploy.Answers
}

// newCheck checks /srv/music as user 1000:1000, installing as user 1000, who
// owns the folder unless owner says otherwise. The probe answers with
// replies in turn.
func newCheck(t *testing.T, ask folderAsker, replies ...preflighttest.Reply) *checkRun {
	r := &checkRun{a: deploy.Answers{MusicDir: "/srv/music", PUID: 1000, PGID: 1000}}
	r.script = &preflighttest.Script{Rules: []preflighttest.Rule{
		{Contains: probeCmd, Replies: replies},
		{Contains: "chmod -R a+rX", Replies: []preflighttest.Reply{{}}},
	}}
	r.check = &folderCheck{out: &r.out, run: r.script.Run, image: "songstress:test", euid: 1000,
		owner: func(string) (int, bool) { return 1000, true }}
	if ask != nil {
		r.check.ask = ask
	}
	return r
}

func (r *checkRun) settle(t *testing.T) {
	t.Helper()
	if err := r.check.settle(&r.a); err != nil {
		t.Fatal(err)
	}
}

func mustDecode(t *testing.T, s string, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(s), v); err != nil {
		t.Fatal(err)
	}
}

func mustSay(t *testing.T, out, want string) {
	t.Helper()
	if !strings.Contains(out, want) {
		t.Errorf("output lacks %q:\n%s", want, out)
	}
}

// A folder Songstress can read is said in the server's words, and nothing is
// asked.
func TestAReadableFolderIsSaid(t *testing.T) {
	for _, f := range []string{"ok.json", "cli_readable.json"} {
		r := newCheck(t, nil, answerLine(t, f))
		r.settle(t)
		mustSay(t, r.out.String(), "Songstress can read your music folder.")
		if r.script.Ran(probeCmd) != 1 {
			t.Errorf("%s: probed %d times", f, r.script.Ran(probeCmd))
		}
	}
}

// With --yes nothing is asked: every answer is shown exactly as the server
// wrote it, then one line says the install goes on. The check runs once.
func TestWithYesEveryAnswerIsShownAndTheInstallGoesOn(t *testing.T) {
	for _, f := range []string{"permission.json", "cli_mode000.json", "empty.json", "cli_empty.json", "no_audio.json",
		"cli_noaudio.json", "links_only.json", "selinux.json", "rootless.json", "share_owner.json", "share_down.json",
		"host_privacy.json"} {
		line := answerLine(t, f)
		var raw struct{ Headline, Sentence, Action string }
		mustDecode(t, line.Out, &raw)
		r := newCheck(t, nil, line)
		before := r.a
		r.settle(t)
		out := r.out.String()
		for _, words := range []string{raw.Headline, raw.Sentence, raw.Action} {
			mustSay(t, out, words)
		}
		mustSay(t, out, "Going on (--yes): Songstress starts anyway, and says the same in the app until it can read the folder.")
		if r.script.Ran(probeCmd) != 1 || !reflect.DeepEqual(r.a, before) {
			t.Errorf("%s: probed %d times, answers %+v", f, r.script.Ran(probeCmd), r.a)
		}
	}
}

// chmod: the installer offers to run the command only when the installing
// user may (root, or the folder's owner), only for the music folder or a
// folder in it, and only on a yes; then it checks again.
func TestChmodIsOfferedOnlyWhenTheInstallerCanRunIt(t *testing.T) {
	ask := &scriptedAsker{t: t, choices: []string{"Let every user on this machine read it"}}
	r := newCheck(t, ask, answerLine(t, "permission.json"), answerLine(t, "ok.json"))
	r.settle(t)
	if r.script.Ran("chmod -R a+rX /srv/music") != 1 || r.script.Ran(probeCmd) != 2 {
		t.Errorf("calls: %q", r.script.Calls)
	}
	mustSay(t, ask.offered[0][0], "Let every user on this machine read it: run chmod -R a+rX /srv/music now (it adds read access for all of them, and removes none)")

	// Not the owner, not root: no chmod; the folder's owner is offered instead.
	ask = &scriptedAsker{t: t, choices: []string{"Run Songstress as the folder's owner"}}
	r = newCheck(t, ask, answerLine(t, "permission.json"), answerLine(t, "ok.json"))
	r.check.owner = func(string) (int, bool) { return 501, true }
	r.settle(t)
	if r.script.Ran("chmod") != 0 {
		t.Error("chmod run by someone who may not")
	}
	if want := []string{"Run Songstress as the folder's owner: user 501, group 0", "Check again (after you fix it yourself)",
		"Go on without fixing it"}; strings.Join(ask.offered[0], "|") != strings.Join(want, "|") {
		t.Errorf("offered %q", ask.offered[0])
	}
	if r.a.PUID != 501 || r.a.PGID != 0 || !r.a.RunAs {
		t.Errorf("run user %d:%d chosen %v", r.a.PUID, r.a.PGID, r.a.RunAs)
	}
	if r.script.Ran("-e PUID=501 -e PGID=0") != 1 {
		t.Errorf("the second check isn't as the new user: %q", r.script.Calls)
	}

	// Root may chmod; the folder outside the music folder is never touched.
	ask = &scriptedAsker{t: t, choices: []string{"Go on"}}
	r = newCheck(t, ask, answerLine(t, "permission.json"))
	r.a.MusicDir = "/srv/other"
	r.check.euid = 0
	r.settle(t)
	if strings.Contains(strings.Join(ask.offered[0], "|"), "chmod") || r.script.Ran("chmod") != 0 {
		t.Errorf("chmod offered outside the music folder: %q", ask.offered[0])
	}
	mustSay(t, r.out.String(), "Going on without fixing it: Songstress starts anyway, and says the same in the app until it can read the folder.")
}

// SELinux: :z is offered with what it does, never for a system folder; the
// check runs again with it.
func TestSELinuxLabelIsOfferedForAMusicFolderOnly(t *testing.T) {
	ask := &scriptedAsker{t: t, choices: []string{"Add :z"}}
	r := newCheck(t, ask, answerLine(t, "selinux.json"), answerLine(t, "ok.json"))
	r.settle(t)
	mustSay(t, ask.offered[0][0], "Add :z to the music line: Docker relabels /srv/music and what is in it, so containers may read it")
	if !r.a.MusicRelabel || r.script.Ran("/srv/music:/music:ro,z") != 1 {
		t.Errorf("relabel %v, calls %q", r.a.MusicRelabel, r.script.Calls)
	}
	for _, dir := range []string{"/", "/home", "/etc", "/srv", "/home/ana", "/Users/ana"} {
		ask = &scriptedAsker{t: t, choices: []string{"Go on"}}
		r = newCheck(t, ask, answerLine(t, "selinux.json"))
		r.a.MusicDir = dir
		r.settle(t)
		if strings.Contains(strings.Join(ask.offered[0], "|"), ":z") || r.a.MusicRelabel {
			t.Errorf("%s: :z offered for a system folder", dir)
		}
		mustSay(t, r.out.String(), dir+" is a system folder: the installer won't add :z to it.")
	}
}

func TestSystemFolders(t *testing.T) {
	home, _ := os.UserHomeDir()
	for dir, want := range map[string]bool{"/": true, "/home": true, "/etc": true, "/usr": true, "/var": true, "/srv": true,
		"/media": true, "/home/ana": true, "/Users/ana": true, home: true, "/srv/music": false, "/mnt/tank/music": false,
		"/home/ana/Music": false, "/media/usb/music": false, "/var/lib/music": false} {
		if got := systemFolder(dir); got != want {
			t.Errorf("systemFolder(%s) = %v", dir, got)
		}
	}
}

// Rootless Docker: run as user 0. A share that answers only its owner: run as
// that owner. Each is a choice, then the check runs again.
func TestTheRunUserIsOfferedWhenTheAnswerNeedsIt(t *testing.T) {
	ask := &scriptedAsker{t: t, choices: []string{"Run Songstress as user 0"}}
	r := newCheck(t, ask, answerLine(t, "rootless.json"), answerLine(t, "ok.json"))
	r.settle(t)
	mustSay(t, ask.offered[0][0], "Run Songstress as user 0, group 0: in rootless Docker that is you, not this machine's root")
	if r.a.PUID != 0 || r.a.PGID != 0 || !r.a.RunAs || r.script.Ran("-e PUID=0 -e PGID=0") != 1 {
		t.Errorf("rootless: %+v %q", r.a, r.script.Calls)
	}
	ask = &scriptedAsker{t: t, choices: []string{"Run Songstress as user 1001"}}
	r = newCheck(t, ask, answerLine(t, "share_owner.json"), answerLine(t, "ok.json"))
	r.settle(t)
	mustSay(t, ask.offered[0][0], "Run Songstress as user 1001, group 1001, who own the share")
	if r.a.PUID != 1001 || r.a.PGID != 1001 || !r.a.RunAs {
		t.Errorf("share owner: %+v", r.a)
	}
}

// A folder with nothing to play in it, or only links out of it: the folder is
// asked for again before anything is written.
func TestTheFolderIsAskedForAgain(t *testing.T) {
	for _, f := range []string{"empty.json", "cli_empty.json", "no_audio.json", "cli_noaudio.json", "links_only.json"} {
		ask := &scriptedAsker{t: t, choices: []string{"Choose another music folder"}, folders: []string{"/srv/music2"}}
		r := newCheck(t, ask, answerLine(t, f), answerLine(t, "ok.json"))
		r.a.MusicRelabel = true
		r.settle(t)
		if r.a.MusicDir != "/srv/music2" || r.a.MusicRelabel || r.script.Ran("-v /srv/music2:/music:ro ") != 1 {
			t.Errorf("%s: %+v %q", f, r.a, r.script.Calls)
		}
	}
}

// Anything else: shown, then check again (after fixing it) or go on. The
// check repeats only when the person asks.
func TestAnythingElseIsCheckAgainOrGoOn(t *testing.T) {
	for _, f := range []string{"share_down.json", "host_privacy.json"} {
		ask := &scriptedAsker{t: t, choices: []string{"Check again", "Check again", "Go on"}}
		line := answerLine(t, f)
		r := newCheck(t, ask, line)
		before := r.a
		r.settle(t)
		for _, o := range ask.offered {
			if strings.Join(o, "|") != "Check again (after you fix it yourself)|Go on without fixing it" {
				t.Errorf("%s: offered %q", f, o)
			}
		}
		if r.script.Ran(probeCmd) != 3 || !reflect.DeepEqual(r.a, before) {
			t.Errorf("%s: probed %d times", f, r.script.Ran(probeCmd))
		}
	}
}

// An image without the probe: nothing is said. A check that could not run
// says so, and never that the folder is readable or not.
func TestAnImageWithoutTheProbeIsQuietAndAFailedCheckSaysSo(t *testing.T) {
	r := newCheck(t, nil, preflighttest.Reply{Out: "usage: library_access start | check <folder>...", Err: preflighttest.Exit(2)})
	r.settle(t)
	if r.out.String() != "" {
		t.Errorf("an image without the probe printed %q", r.out.String())
	}
	r = newCheck(t, &scriptedAsker{t: t}, preflighttest.Reply{Out: "Traceback (most recent call last):\nOSError: boom", Err: preflighttest.Exit(1)})
	r.settle(t)
	out := r.out.String()
	mustSay(t, out, "The check of your music folder could not run: OSError: boom. The install goes on.")
	for _, never := range []string{"can read", "can’t", "can't read"} {
		if strings.Contains(out, never) {
			t.Errorf("a failed check said %q: %s", never, out)
		}
	}
}

// The check runs on the image this run installs, once it is on this machine
// and before a file is written. An override that isn't here, and that no
// registry has, is not checked.
func TestTheFolderIsCheckedOnTheImageBeforeAnythingIsWritten(t *testing.T) {
	dir := t.TempDir()
	s := &preflighttest.Script{Rules: []preflighttest.Rule{
		{Contains: "image inspect", Replies: []preflighttest.Reply{{Out: "sha256:1"}}},
		{Contains: probeCmd, Replies: []preflighttest.Reply{answerLine(t, "permission.json")}},
	}}
	var out strings.Builder
	r := &installRun{out: &out, run: s.Run, image: "songstress:pin", pinned: "songstress:pin"}
	a := deploy.Answers{InstallDir: dir, MusicDir: "/srv/music", PUID: 1000, PGID: 1000}
	if err := r.checkFolder(&a); err != nil {
		t.Fatal(err)
	}
	if len(s.Calls) != 2 || !strings.Contains(s.Calls[0], "image inspect --format {{.Id}} songstress:pin") ||
		!strings.Contains(s.Calls[1], "--entrypoint songstress-library-access songstress:pin probe /music") {
		t.Errorf("calls %q", s.Calls)
	}
	mustSay(t, out.String(), "Songstress isn’t allowed to open your music folder.")
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Errorf("written before the check: %v", files)
	}

	s = &preflighttest.Script{Rules: []preflighttest.Rule{
		{Contains: "image inspect", Replies: []preflighttest.Reply{{Err: preflighttest.Exit(1)}}},
		{Contains: "docker pull", Replies: []preflighttest.Reply{{Out: "pull access denied", Err: preflighttest.Exit(1)}}},
	}}
	r = &installRun{out: &out, run: s.Run, image: "songstress:local", pinned: "songstress:pin"}
	if err := r.checkFolder(&a); err != nil || s.Ran(probeCmd) != 0 {
		t.Errorf("a local override: %v %q", err, s.Calls)
	}
}

// :z stays for the folder it was chosen for, and goes with another folder.
func TestARelabelIsKeptForItsFolder(t *testing.T) {
	prev := deploy.Existing{HasLock: true, Lock: deploy.Lock{Answers: deploy.Answers{MusicDir: "/srv/music", MusicRelabel: true}}}
	for dir, want := range map[string]bool{"/srv/music": true, "/srv/other": false} {
		a := deploy.Answers{MusicDir: dir}
		keepRelabel(&a, prev)
		if a.MusicRelabel != want {
			t.Errorf("%s: relabel %v", dir, a.MusicRelabel)
		}
	}
}

// answerAt is a real probe line about dir instead of /srv/music.
func answerAt(t *testing.T, name, dir string) preflighttest.Reply {
	r := answerLine(t, name)
	r.Out = strings.ReplaceAll(r.Out, "/srv/music", dir)
	return r
}

// chmod -R a+rX on a home folder itself, on /, or on a top-level folder makes
// everything in it readable by everyone (keys, mail): the installer never
// offers to run it there, for the owner or for root. It shows the server's
// words, and offers another folder and, as it can, the folder's owner. A
// music folder inside a home is still offered chmod.
func TestChmodIsNeverOfferedOnASystemFolder(t *testing.T) {
	for _, dir := range []string{"/home/ana", "/Users/ana", "/", "/srv"} {
		for _, euid := range []int{1000, 0} {
			ask := &scriptedAsker{t: t, choices: []string{"Go on"}}
			r := newCheck(t, ask, answerAt(t, "permission.json", dir))
			r.a.MusicDir, r.check.euid = dir, euid
			r.settle(t)
			offered := strings.Join(ask.offered[0], "|")
			if strings.Contains(offered, "chmod") || r.script.Ran("chmod") != 0 {
				t.Errorf("%s as %d: chmod offered: %q", dir, euid, ask.offered[0])
			}
			if !strings.Contains(offered, "Choose another music folder") ||
				!strings.Contains(offered, "Run Songstress as the folder's owner: user 501, group 0") {
				t.Errorf("%s as %d: offered %q", dir, euid, ask.offered[0])
			}
			mustSay(t, r.out.String(), dir+" is a system folder: the installer won't run chmod on it.")
			mustSay(t, r.out.String(), "sudo chmod -R a+rX "+dir) // the server's words are still shown
		}
	}
	ask := &scriptedAsker{t: t, choices: []string{"Let every user on this machine read it"}}
	r := newCheck(t, ask, answerAt(t, "permission.json", "/home/ana/Music"), answerLine(t, "ok.json"))
	r.a.MusicDir = "/home/ana/Music"
	r.settle(t)
	if r.script.Ran("chmod -R a+rX /home/ana/Music") != 1 {
		t.Errorf("a music folder inside a home: %q", r.script.Calls)
	}
	if strings.Contains(strings.Join(ask.offered[0], "|"), "Choose another music folder") {
		t.Errorf("another folder offered beside a chmod that may run: %q", ask.offered[0])
	}
}
