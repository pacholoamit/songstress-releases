package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/pacholoamit/songstress-releases/cli/internal/deploy"
	"github.com/pacholoamit/songstress-releases/cli/internal/execute"
	"github.com/pacholoamit/songstress-releases/cli/internal/ui"
	"github.com/pacholoamit/songstress-releases/cli/internal/verify"
)

// errNotWorking ends an install that started but doesn't work yet; the
// report above it says what to do.
var errNotWorking = errors.New("Songstress isn't working yet: the next step is above")

// failedRun is what the report on a failed verify says.
type failedRun struct {
	err         error
	ps          string // docker compose ps
	answering   bool   // the web app answers
	lan         string // this machine's LAN address ("" unknown)
	composeArgs []string
	again       string // the command that re-runs this install
	rerun       bool   // an update: previous/ holds what it replaced
}

// reportFailed tells a person whose install started but doesn't work yet
// what runs, what still works, the one next step, and how to stop or undo.
func (r *installRun) reportFailed(ctx context.Context, a deploy.Answers, composeArgs []string, err error) {
	again := "songstress install"
	if a.InstallDir != defaultInstallDir() {
		again += " --install-dir " + a.InstallDir
	}
	stack := verify.Stack{Base: fmt.Sprintf("http://127.0.0.1:%d", a.Port)}
	fmt.Fprintln(r.out)
	printVerifyFailed(r.out, a, failedRun{
		err: err, ps: execute.PS(a.InstallDir, composeArgs, r.run), answering: stack.Answering(ctx), lan: lanAddress(),
		composeArgs: composeArgs, again: again, rerun: r.prev.Found(),
	})
}

func printVerifyFailed(out io.Writer, a deploy.Answers, f failedRun) {
	line := func(s string) { fmt.Fprintln(out, ui.Styles.Dim.Render(s)) }
	compose := "cd " + a.InstallDir + " && docker compose"
	if len(f.composeArgs) > 0 {
		compose += " " + strings.Join(f.composeArgs, " ")
	}
	logs := compose + " logs songstress"

	var lib *verify.LibraryError
	if errors.As(f.err, &lib) {
		fmt.Fprintln(out, ui.Styles.Err.Render("✗ Songstress is running, but it can't read your music folder yet."))
		if lib.Reason != "" {
			fmt.Fprintln(out, "  Songstress says: "+lib.Reason)
		}
		if lib.Action != "" && lib.AfterFix != "" {
			fmt.Fprintln(out, "  to fix it: "+lib.Action)
		}
		line(libraryNextStep(lib, f.again))
	} else {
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
	local := fmt.Sprintf("http://localhost:%d", a.Port)
	if f.answering {
		works := "  still works: the web app at " + local
		if f.lan != "" {
			works += fmt.Sprintf(" (from another device: http://%s:%d)", f.lan, a.Port)
		}
		line(works)
	} else {
		line("  the web app doesn't answer at " + local)
	}
	if lib != nil {
		line("  its log: " + logs)
	}
	line("  to stop it: " + compose + " down (your data stays in " + filepath.Join(a.InstallDir, "data") + ")")
	if f.rerun {
		line("  to undo this run: the files it replaced are in " + filepath.Join(a.InstallDir, previousDir) +
			" (README, \"Rolling back\")")
	} else {
		line("  to remove it: stop it, then delete " + a.InstallDir)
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
