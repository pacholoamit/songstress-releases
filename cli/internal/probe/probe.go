// Package probe asks the Songstress image whether it can read the music
// folder, before the first start: it runs the image's own check
// (`songstress-library-access probe`) in a throwaway container and reads its
// one-line answer. The words in the answer are the server's, and reach the
// person unchanged.
package probe

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/pacholoamit/songstress-releases/cli/internal/preflight"
)

// Kind is what came back.
type Kind int

const (
	// Answered: the probe answered (readable or not).
	Answered Kind = iota
	// Unsupported: the image has no probe (before the release that added it);
	// nothing can be said about the folder, and nothing is.
	Unsupported
	// Failed: the check could not run, or answered in a way that can't be
	// trusted. The folder is neither readable nor unreadable as far as the
	// installer knows.
	Failed
	// Refused: Docker refused to mount the music folder, so the check's
	// container never started: Docker can't open the folder, and Songstress,
	// started the same way, can't start with it. Docker Desktop does this
	// for a folder its file sharing may not open (a mode-000 folder on a Mac).
	Refused
)

// Facts are the probe's facts the installer acts on (it sends more).
type Facts struct {
	// Fix names the remedy: none, chmod, music_dir, volume, selinux_label,
	// privacy, share_uid, share_owner, share_export, remount, puid_root,
	// real_folder, look, or one a newer server adds.
	Fix string `json:"fix"`
	// AfterFix: check_again or restart.
	AfterFix string `json:"after_fix"`
	// HostFolder is the folder that couldn't be read, by its path on this
	// machine ("" when the probe can't tell).
	HostFolder string `json:"host_folder"`
	// OwnerUID / OwnerGID own that folder (nil when unknown).
	OwnerUID *int   `json:"owner_uid"`
	OwnerGID *int   `json:"owner_gid"`
	Mode     string `json:"mode"`
	// FS is the kind of filesystem the probe's mount table names: local, nfs,
	// desktop_fuse (Docker Desktop's file sharing, where every file shows as
	// owned by whoever looks), unknown, ….
	FS string `json:"fs"`
}

// User is who the probe checked as: the user Songstress would run as.
type User struct {
	UID int    `json:"uid"`
	GID int    `json:"gid"`
	Why string `json:"why"`
}

// Answer is the probe's one line.
type Answer struct {
	Code     string `json:"code"`
	Facts    Facts  `json:"facts"`
	Headline string `json:"headline"`
	Sentence string `json:"sentence"`
	Action   string `json:"action"`
	// Command is the exact line the action has the person run or type, apart
	// from it (two .env lines are one value with a line break); "" when it has
	// none, and from servers before songstress 4810f1c58, whose action wrote
	// its command out.
	Command string `json:"command"`
	User    User   `json:"user"`
}

// Readable: Songstress can read the folder.
func (a Answer) Readable() bool { return a.Code == "ok" }

// Result is one check.
type Result struct {
	Kind   Kind
	Answer Answer // when Answered
	// Detail, when Failed: what went wrong, in Docker's or the probe's words;
	// when Refused: Docker's reason ("permission denied", say).
	Detail string
}

// Request is what to check, and as whom.
type Request struct {
	Image    string
	MusicDir string // the music folder on this machine
	// PUID / PGID are the ids .env gives Songstress, so the check is the
	// start's own.
	PUID, PGID int
	// Relabel mounts the folder with :z (SELinux), as compose will.
	Relabel bool
}

// usage is what the image's program prints for a command it doesn't know:
// images from v0.45.0 up to the probe's release have the program but not the
// probe, and exit 2 with it.
const usage = "usage: library_access start | check <folder>..."

// program is the image's folder check, also its --entrypoint.
const program = "songstress-library-access"

// Args are `docker`'s arguments for the check: a throwaway container with no
// network, the music folder read-only, as the run user.
func (r Request) Args() []string {
	mount := r.MusicDir + ":/music:ro"
	if r.Relabel {
		mount += ",z"
	}
	return []string{"run", "--rm", "--network", "none", "-v", mount,
		"-e", fmt.Sprintf("PUID=%d", r.PUID), "-e", fmt.Sprintf("PGID=%d", r.PGID),
		"-e", "SONGSTRESS_MUSIC_HOST_DIR=" + r.MusicDir,
		"--entrypoint", program, r.Image, "probe", "/music"}
}

// Run runs the check.
func Run(run preflight.Runner, r Request) Result {
	return Parse(run("docker", r.Args()...))
}

// Parse reads what the check printed (Docker's lines and the probe's,
// together) and how it exited. An answer is a line of JSON with a code and a
// headline, and an exit status that agrees with it (0 for ok, 1 otherwise);
// Docker refusing to mount the folder is the answer that Docker can't open
// it; the program's usage with status 2, or Docker not finding the program
// (127), is an image without the probe; anything else could not run.
func Parse(out string, err error) Result {
	code, coded := exitCode(err)
	if !coded && err != nil {
		return failed(out, err)
	}
	if code != 0 {
		if reason, ok := mountRefused(out); ok {
			return Result{Kind: Refused, Detail: reason}
		}
	}
	if code == 2 && strings.Contains(out, usage) ||
		code == 127 && strings.Contains(out, program) {
		return Result{Kind: Unsupported}
	}
	a, ok := answerIn(out)
	switch {
	case !ok:
		return failed(out, err)
	case a.Readable() && code != 0:
		return Result{Kind: Failed, Detail: fmt.Sprintf("the check said ok, but exited with status %d", code)}
	case !a.Readable() && code != 1:
		return Result{Kind: Failed, Detail: fmt.Sprintf("the check found a problem, but exited with status %d", code)}
	}
	return Result{Kind: Answered, Answer: a}
}

// exitCode is err's exit status (0 for nil); coded is false for an error
// that has none (Docker itself couldn't be started).
func exitCode(err error) (code int, coded bool) {
	if err == nil {
		return 0, true
	}
	var e interface{ ExitCode() int }
	if errors.As(err, &e) {
		return e.ExitCode(), true
	}
	return 0, false
}

// answerIn finds the probe's line among the output's.
func answerIn(out string) (Answer, bool) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var a Answer
		if json.Unmarshal([]byte(line), &a) == nil && a.Code != "" && a.Headline != "" {
			return a, true
		}
	}
	return Answer{}, false
}

// Docker's words when it won't mount a folder, the smallest parts that stay
// the same: the daemon's ("error while creating mount source path '<dir>':
// mkdir <dir>: permission denied", which Docker Desktop for Mac gives a
// folder its file sharing can't open), and Docker Desktop's own for a folder
// outside its file sharing ("Mounts denied: The path <dir> is not shared from
// the host and is not known to Docker. …"), which a Refused's Detail then
// starts with.
const (
	mountSourceError = "error while creating mount source path "
	MountsDenied     = "Mounts denied:"
)

// mountRefused finds Docker refusing the folder in out, and its reason.
func mountRefused(out string) (reason string, ok bool) {
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, mountSourceError) {
			return strings.TrimSpace(line[strings.LastIndex(line, ": ")+2:]), true
		}
	}
	if i := strings.Index(out, MountsDenied); i >= 0 {
		said := strings.Join(strings.Fields(out[i:]), " ")
		if end := strings.Index(said, ". "); end >= 0 {
			said = said[:end+1]
		}
		return said, true
	}
	return "", false
}

// daemonSays marks the line where Docker's daemon says why it refused.
const daemonSays = "Error response from daemon: "

// dockerHint is the line Docker prints last after any refusal
// ("Run 'docker run --help' for more information"): never a reason.
func dockerHint(line string) bool {
	return strings.HasPrefix(line, "Run 'docker") && strings.HasSuffix(line, "for more information")
}

// failed says what went wrong: the daemon's own reason when Docker refused
// the container, else the output's last line (a crash's error is last) that
// isn't Docker's usage hint, else the error.
func failed(out string, err error) Result {
	detail := ""
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		line = strings.TrimSpace(line)
		if i := strings.Index(line, daemonSays); i >= 0 {
			detail = line[i+len(daemonSays):]
			break
		}
		if line != "" && !dockerHint(line) {
			detail = line
		}
	}
	switch {
	case detail != "":
	case err != nil:
		detail = err.Error()
	default:
		detail = "the check printed nothing"
	}
	if len(detail) > 300 {
		detail = detail[:300] + "…"
	}
	return Result{Kind: Failed, Detail: detail}
}
