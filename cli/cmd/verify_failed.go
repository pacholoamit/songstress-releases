package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/pacholoamit/songstress-releases/cli/internal/deploy"
	"github.com/pacholoamit/songstress-releases/cli/internal/execute"
	"github.com/pacholoamit/songstress-releases/cli/internal/preflight"
	"github.com/pacholoamit/songstress-releases/cli/internal/ui"
	"github.com/pacholoamit/songstress-releases/cli/internal/verify"
)

// errNotWorking ends an install that started but doesn't work yet; the
// report above it says what to do.
var errNotWorking = errors.New("Songstress isn't working yet: the next step is above")

// failedRun is what the report on a failed verify says.
type failedRun struct {
	err       error
	ps        string // docker compose ps
	answering bool   // the web app answers
	lan       string // this machine's LAN address ("" unknown)
	again     string // the command that re-runs this install
	left      leftover
	// health is the container's, as Docker's healthcheck saw it ("healthy":
	// the server answers inside it).
	health string
	// freePort is a port free on this machine for the dashboard (0: none found).
	freePort int
}

// reportFailed tells a person whose install started but doesn't work yet
// what runs, what still works, the one next step, and how to stop or undo.
func (r *installRun) reportFailed(ctx context.Context, a deploy.Answers, left leftover, err error) {
	stack := verify.Stack{Base: fmt.Sprintf("http://127.0.0.1:%d", a.Port)}
	free, _ := nextFree(a.Port, func(p int) bool { return p == a.VoicePort || !preflight.PortFree(p) })
	fmt.Fprintln(r.out)
	printVerifyFailed(r.out, a, failedRun{
		err: err, ps: execute.PS(a.InstallDir, left.composeArgs, r.run), answering: stack.Answering(ctx), lan: lanAddress(),
		again: rerunCommand(a.InstallDir), left: left, health: execute.Health(a.InstallDir, left.composeArgs, r.run),
		freePort: free,
	})
}

func printVerifyFailed(out io.Writer, a deploy.Answers, f failedRun) {
	line := func(s string) { fmt.Fprintln(out, ui.Styles.Dim.Render(s)) }
	logs := f.left.compose() + " logs songstress"
	local := fmt.Sprintf("http://localhost:%d", a.Port)
	// Healthy inside, unanswered here: its log says all is well.
	unreachable := f.health == "healthy" && !f.answering

	var lib *verify.LibraryError
	switch {
	case errors.As(f.err, &lib):
		fmt.Fprintln(out, ui.Styles.Err.Render("✗ Songstress is running, but it can't read your music folder yet."))
		if lib.Reason != "" {
			fmt.Fprintln(out, "  Songstress says: "+lib.Reason)
		}
		if lib.Action != "" && lib.AfterFix != "" {
			printAction(out, "to fix it: "+lib.Action, lib.Command)
		}
		line(libraryNextStep(lib, f.again))
	case unreachable:
		fmt.Fprintln(out, ui.Styles.Err.Render("✗ Songstress is running and healthy, but this machine gets no answer from it at "+local+"."))
		line(fmt.Sprintf("  Usually another program holds port %d, or a firewall or VPN client keeps connections to it from arriving.", a.Port))
		port := "<another port>`"
		if f.freePort > 0 {
			port = fmt.Sprintf("%d` (%d is free)", f.freePort, f.freePort)
		}
		line("  next step: run it on another port: `" + f.again + " --port " + port)
	default:
		fmt.Fprintln(out, ui.Styles.Err.Render("✗ The install didn't finish: "+f.err.Error()))
		line("  next step: its log says why: " + logs)
	}

	if ps := strings.TrimSpace(f.ps); ps != "" {
		line("  running now:")
		for _, l := range strings.Split(ps, "\n") {
			line("    " + l)
		}
	} else {
		line("  running now: nothing docker compose lists")
	}
	switch {
	case f.answering:
		works := "  still works: the web app at " + local
		if f.lan != "" {
			works += fmt.Sprintf(" (from another device: http://%s:%d)", f.lan, a.Port)
		}
		line(works)
	case !unreachable: // else the headline said it
		line("  the web app doesn't answer at " + local)
	}
	if lib != nil {
		line("  its log: " + logs)
	}
	for _, s := range f.left.undo(true) {
		line(s)
	}
}

// libraryNextStep follows the server's check (what follows the fix; its
// action is said above), never a table of codes here. Without a check (a
// server before it, or none kept yet), the re-run, whose folder check says
// the rest.
func libraryNextStep(lib *verify.LibraryError, again string) string {
	switch lib.AfterFix {
	case "check_again":
		return "  next step: fix it, then press Check again in Songstress (setup, or Manage ▸ Library): no re-run needed"
	case "restart":
		return "  next step: fix it, then run this installer again: `" + again + "`"
	}
	return "  next step: fix that, then re-run `" + again + "`: it checks the folder again before it starts Songstress, " +
		"and offers what it can fix itself"
}
