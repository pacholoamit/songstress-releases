// Package execute shells out to docker compose — the "bring it up" half of
// install. All exec goes through preflight.Runner so the sequencing is
// unit-testable. Whether the result actually WORKS is internal/verify's job.
package execute

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/pacholoamit/songstress-releases/cli/internal/preflight"
)

// Shower runs a command with its output on the terminal.
type Shower func(name string, args ...string) error

// ShowOnTerminal is the real Shower.
func ShowOnTerminal(name string, args ...string) error {
	c := exec.Command(name, args...)
	c.Stdout, c.Stderr = os.Stdout, os.Stdout
	return c.Run()
}

// absArgs anchors `-f <file>` arguments to dir — docker compose resolves -f
// against the process cwd, not --project-directory.
func absArgs(dir string, composeArgs []string) []string {
	out := make([]string, len(composeArgs))
	for i, a := range composeArgs {
		if strings.HasPrefix(a, "-") || filepath.IsAbs(a) {
			out[i] = a
		} else {
			out[i] = filepath.Join(dir, a)
		}
	}
	return out
}

// Up pulls images then starts the stack. Progress lines go through report
// (nil = silent). show, when set, runs the pull with Docker's own progress on
// the terminal: a first pull is gigabytes, and a silent one looked hung.
//
// A failed pull stops the install with the registry's own error: a pinned tag
// that doesn't exist must say so. (Pulling with --ignore-pull-failures hid
// exactly that — a manifest pinned an unpublished image and every install died
// later in `up` with a confusing message.) localImage tolerates pull failures
// for a locally built override image (--songstress-image when testing), which
// no registry has; `up -d` is then the integrity gate.
//
// `up` removes the containers of services this run no longer generates —
// the gluetun of a compose.vpn.yaml the operator deleted, the side-cars and
// the music server an install from before ran beside Songstress — instead of
// leaving them running beside the new stack.
func Up(dir string, composeArgs []string, run preflight.Runner, show Shower, report func(string), localImage bool) error {
	say := func(s string) {
		if report != nil {
			report(s)
		}
	}
	base := compose(dir, composeArgs)

	say("Pulling images (a first install downloads a few GB)…")
	pull := append(base, "pull")
	if localImage {
		pull = append(pull, "--ignore-pull-failures")
	}
	if show != nil {
		if err := show("docker", pull...); err != nil {
			return fmt.Errorf("docker compose pull failed (Docker's output is above): %w", err)
		}
	} else if out, err := run("docker", pull...); err != nil {
		return fmt.Errorf("docker compose pull failed: %w\n%s", err, out)
	}
	say("Starting services…")
	if out, err := run("docker", append(base, "up", "-d", "--quiet-pull", "--remove-orphans")...); err != nil {
		return fmt.Errorf("docker compose up failed: %w\n%s", err, out)
	}
	return nil
}

// compose is `docker compose`'s arguments for the install in dir.
func compose(dir string, composeArgs []string) []string {
	return append([]string{"compose", "--project-directory", dir}, absArgs(dir, composeArgs)...)
}

// PS returns `docker compose ps` output for the success report.
func PS(dir string, composeArgs []string, run preflight.Runner) string {
	out, _ := run("docker", append(compose(dir, composeArgs), "ps", "--format", "table {{.Name}}\t{{.Status}}")...)
	return out
}

// Health is the songstress container's health as Docker's healthcheck last
// saw it ("healthy", "unhealthy", "starting"), or "" when it has none or
// Docker can't say. Healthy means the server answers inside the container.
func Health(dir string, composeArgs []string, run preflight.Runner) string {
	out, err := run("docker", append(compose(dir, composeArgs), "ps", "--format", "{{.Health}}", "songstress")...)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}
