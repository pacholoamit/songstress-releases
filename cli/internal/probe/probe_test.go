package probe

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pacholoamit/songstress-releases/cli/internal/preflight/preflighttest"
)

// Each testdata/*.json is one line the server's probe printed (README in
// testdata says how each was made). The probe exits 0 for ok and 1 for any
// other answer.
var fixtures = []struct {
	file, code, fix string
	exit            int
}{
	{"ok.json", "ok", "none", 0},
	{"cli_readable.json", "ok", "none", 0},
	{"permission.json", "permission", "chmod", 1},
	{"cli_mode000.json", "permission", "chmod", 1},
	{"empty.json", "empty", "music_dir", 1},
	{"cli_empty.json", "empty", "volume", 1},
	{"no_audio.json", "no_audio", "music_dir", 1},
	{"cli_noaudio.json", "no_audio", "volume", 1},
	{"links_only.json", "links_only", "real_folder", 1},
	{"selinux.json", "selinux", "selinux_label", 1},
	{"rootless.json", "rootless", "puid_root", 1},
	{"share_owner.json", "share_refused", "share_owner", 1},
	{"share_down.json", "share_down", "remount", 1},
	{"host_privacy.json", "host_privacy", "privacy", 1},
	{"cmd_ok.json", "ok", "none", 0},
	{"cmd_permission.json", "permission", "chmod", 1},
	{"cmd_permission_desktop.json", "permission", "chmod", 1},
	{"cmd_empty.json", "empty", "music_dir", 1},
	{"cmd_no_audio.json", "no_audio", "music_dir", 1},
	{"cmd_links_only.json", "links_only", "real_folder", 1},
	{"cmd_selinux.json", "selinux", "selinux_label", 1},
	{"cmd_rootless.json", "rootless", "puid_root", 1},
	{"cmd_share_owner.json", "share_refused", "share_owner", 1},
	{"cmd_share_down.json", "share_down", "remount", 1},
	{"cmd_share_uid.json", "share_refused", "share_uid", 1},
	{"cmd_host_privacy.json", "host_privacy", "privacy", 1},
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func exit(code int) error {
	if code == 0 {
		return nil
	}
	return preflighttest.Exit(code)
}

// The server's words reach the person exactly as it wrote them.
func TestEveryAnswerIsReadAsTheServerWroteIt(t *testing.T) {
	for _, f := range fixtures {
		line := fixture(t, f.file)
		got := Parse(line, exit(f.exit))
		if got.Kind != Answered {
			t.Errorf("%s: kind %v (%s), want an answer", f.file, got.Kind, got.Detail)
			continue
		}
		var raw struct{ Code, Headline, Sentence, Action, Command string }
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			t.Fatal(err)
		}
		a := got.Answer
		if a.Code != f.code || a.Facts.Fix != f.fix {
			t.Errorf("%s: %s/%s, want %s/%s", f.file, a.Code, a.Facts.Fix, f.code, f.fix)
		}
		if a.Headline != raw.Headline || a.Sentence != raw.Sentence || a.Action != raw.Action || a.Command != raw.Command {
			t.Errorf("%s: the words changed on the way:\n%q\n%q\n%q\n%q", f.file, a.Headline, a.Sentence, a.Action, a.Command)
		}
		if a.Readable() != (f.code == "ok") {
			t.Errorf("%s: Readable() = %v", f.file, a.Readable())
		}
	}
	p := Parse(fixture(t, "permission.json"), exit(1)).Answer
	if p.Action != "On your server, let every user read your music folder and what is in it: sudo chmod -R a+rX /srv/music. That only adds read access." {
		t.Errorf("action: %q", p.Action)
	}
	if p.Facts.HostFolder != "/srv/music" || p.Facts.OwnerUID == nil || *p.Facts.OwnerUID != 501 || p.User.UID != 1000 {
		t.Errorf("facts: %+v user %+v", p.Facts, p.User)
	}
	s := Parse(fixture(t, "share_owner.json"), exit(1)).Answer
	if s.Facts.OwnerUID == nil || *s.Facts.OwnerUID != 1001 || s.Facts.OwnerGID == nil || *s.Facts.OwnerGID != 1001 {
		t.Errorf("share owner facts: %+v", s.Facts)
	}
}

// A newer server says the action's command apart from it: read exactly, two
// .env lines as one value with a line break; an older server's answer has
// none (""). Its facts name Docker Desktop's file sharing (fs desktop_fuse).
func TestTheCommandIsReadAsTheServerWroteIt(t *testing.T) {
	for file, want := range map[string]string{"permission.json": "", "rootless.json": "",
		"cmd_permission.json": "sudo chmod -R a+rX /srv/music", "cmd_permission_desktop.json": "chmod -R a+rX /srv/music",
		"cmd_rootless.json": "PUID=0\nPGID=0", "cmd_share_owner.json": "PUID=1001\nPGID=1001",
		"cmd_share_down.json": "docker compose restart", "cmd_share_uid.json": "uid=1000,gid=1000",
		"cmd_host_privacy.json": ""} {
		if got := Parse(fixture(t, file), exit(1)).Answer.Command; got != want {
			t.Errorf("%s: command %q, want %q", file, got, want)
		}
	}
	for file, want := range map[string]string{"permission.json": "local", "cmd_permission_desktop.json": "desktop_fuse",
		"host_privacy.json": "desktop_fuse", "cli_mode000.json": "unknown"} {
		if got := Parse(fixture(t, file), exit(1)).Answer.Facts.FS; got != want {
			t.Errorf("%s: fs %q, want %q", file, got, want)
		}
	}
}

// Docker's own lines (a platform warning, say) may come before the answer.
func TestTheAnswerIsFoundAmongDockersLines(t *testing.T) {
	out := "WARNING: The requested image's platform (linux/amd64) does not match the detected host platform (linux/arm64/v8) and no specific platform was requested\n" +
		fixture(t, "permission.json")
	if got := Parse(out, exit(1)); got.Kind != Answered || got.Answer.Code != "permission" {
		t.Errorf("got %v %+v", got.Kind, got.Answer)
	}
}

// Images from v0.45.0 to v0.57.0 have the program but not its probe: it
// prints its usage and exits 2 (taken by running v0.57.0's library_access.py
// with `probe /music`). Images before v0.45.0 don't have the program, and
// Docker says so with 127. Both are "can't check", and quiet.
func TestAnImageWithoutTheProbeCantCheck(t *testing.T) {
	for name, c := range map[string]struct {
		out  string
		code int
	}{
		"v0.45.0 to v0.57.0": {"usage: library_access start | check <folder>...", 2},
		"before v0.45.0":     {`docker: Error response from daemon: failed to create task for container: failed to create shim task: OCI runtime create failed: runc create failed: unable to start container process: error during container init: exec: "songstress-library-access": executable file not found in $PATH: unknown.`, 127},
	} {
		if got := Parse(c.out, exit(c.code)); got.Kind != Unsupported {
			t.Errorf("%s: kind %v, want Unsupported", name, got.Kind)
		}
	}
}

// Anything else is a check that could not run: never readable, never not.
func TestAProbeThatCrashesOrPrintsJunkCouldNotRun(t *testing.T) {
	cases := map[string]struct {
		out    string
		err    error
		detail string
	}{
		"a crash": {"Traceback (most recent call last):\n  File \"/app/library_access.py\", line 1, in <module>\nOSError: [Errno 5] Input/output error",
			preflighttest.Exit(1), "OSError: [Errno 5] Input/output error"},
		"junk, exit 0":            {"hello", nil, "hello"},
		"nothing":                 {"", nil, "the check printed nothing"},
		"a cut-off answer":        {`{"code": "permission", "facts": {`, preflighttest.Exit(1), `{"code": "permission", "facts": {`},
		"ok, but exit 1":          {fixture(t, "ok.json"), preflighttest.Exit(1), "the check said ok, but exited with status 1"},
		"a problem, but exit 0":   {fixture(t, "permission.json"), nil, "the check found a problem, but exited with status 0"},
		"usage with another exit": {"usage: library_access start | check <folder>...", preflighttest.Exit(1), "usage: library_access start | check <folder>..."},
		"Docker down": {"docker: Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?",
			preflighttest.Exit(125), "docker: Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?"},
		"no docker":            {"", errors.New(`exec: "docker": executable file not found in $PATH`), `exec: "docker": executable file not found in $PATH`},
		"an answer of no kind": {`{"code": "", "headline": ""}`, preflighttest.Exit(1), `{"code": "", "headline": ""}`},
	}
	for name, c := range cases {
		got := Parse(c.out, c.err)
		if got.Kind != Failed {
			t.Errorf("%s: kind %v, want Failed", name, got.Kind)
		}
		if got.Detail != c.detail {
			t.Errorf("%s: detail %q, want %q", name, got.Detail, c.detail)
		}
	}
}

// Docker Desktop refuses to mount a folder it can't open, so the check's
// container never starts (testdata/docker_mount_refused.txt is what Docker
// printed on a Mac for a mode-000 folder, exit 126). That is the answer
// "Docker can't open this folder", with Docker's reason, and never its usage
// hint.
func TestDockerRefusingTheFolderIsAnAnswer(t *testing.T) {
	cases := map[string]struct {
		out    string
		code   int
		reason string
	}{
		"mode 000 on Docker Desktop for Mac (run)": {fixture(t, "docker_mount_refused.txt"), 126, "permission denied"},
		// Not run: the same daemon line, with the reason a refusal by macOS's
		// privacy settings gives.
		"macOS privacy (not run)": {"docker: Error response from daemon: error while creating mount source path '/host_mnt/Users/ana/Music': mkdir /host_mnt/Users/ana/Music: operation not permitted\n\nRun 'docker run --help' for more information",
			126, "operation not permitted"},
		// Not run: Docker Desktop's words for a folder outside its file
		// sharing (named in Docker's documentation).
		"not shared (not run)": {"docker: Error response from daemon: Mounts denied: \nThe path /opt/music is not shared from the host and is not known to Docker.\nYou can configure shared paths from Docker -> Preferences... -> Resources -> File Sharing.\n\nRun 'docker run --help' for more information",
			125, "Mounts denied: The path /opt/music is not shared from the host and is not known to Docker."},
	}
	for name, c := range cases {
		got := Parse(c.out, exit(c.code))
		if got.Kind != Refused || got.Detail != c.reason {
			t.Errorf("%s: %v %q, want Refused %q", name, got.Kind, got.Detail, c.reason)
		}
	}
}

// A check whose container Docker couldn't start for another reason says
// Docker's own reason, the daemon's line, not the usage hint printed last.
func TestACheckDockerCouldNotStartSaysDockersReason(t *testing.T) {
	out := "docker: Error response from daemon: failed to create task for container: failed to create shim task: OCI runtime create failed: cgroup: memory limit too low: unknown\n\nRun 'docker run --help' for more information"
	got := Parse(out, exit(125))
	if want := "failed to create task for container: failed to create shim task: OCI runtime create failed: cgroup: memory limit too low: unknown"; got.Kind != Failed || got.Detail != want {
		t.Errorf("%v %q, want Failed %q", got.Kind, got.Detail, want)
	}
	got = Parse("docker: invalid reference format.\n\nRun 'docker run --help' for more information", exit(125))
	if got.Kind != Failed || got.Detail != "docker: invalid reference format." {
		t.Errorf("no daemon line: %v %q", got.Kind, got.Detail)
	}
}

// The check runs the image's probe in a throwaway container, with the music
// folder read-only, as the user Songstress will run as, and with no network.
func TestTheCheckRunsTheProbeInAThrowawayContainer(t *testing.T) {
	req := Request{Image: "ghcr.io/pacholoamit/songstress:v1", MusicDir: "/srv/music", PUID: 1000, PGID: 100}
	want := []string{"run", "--rm", "--network", "none", "-v", "/srv/music:/music:ro",
		"-e", "PUID=1000", "-e", "PGID=100", "-e", "SONGSTRESS_MUSIC_HOST_DIR=/srv/music",
		"--entrypoint", "songstress-library-access", "ghcr.io/pacholoamit/songstress:v1", "probe", "/music"}
	if got := req.Args(); !reflect.DeepEqual(got, want) {
		t.Errorf("args:\n%q\nwant\n%q", got, want)
	}
	req.Relabel = true
	if got := req.Args(); got[5] != "/srv/music:/music:ro,z" {
		t.Errorf("relabelled mount: %q", got[5])
	}
	s := &preflighttest.Script{Rules: []preflighttest.Rule{{Contains: "songstress-library-access", Replies: []preflighttest.Reply{
		{Out: fixture(t, "ok.json")}}}}}
	if got := Run(s.Run, req); got.Kind != Answered || !got.Answer.Readable() {
		t.Errorf("Run: %v %+v", got.Kind, got.Answer)
	}
	if s.Calls[0] != "docker "+strings.Join(req.Args(), " ") {
		t.Errorf("ran %q", s.Calls[0])
	}
}
