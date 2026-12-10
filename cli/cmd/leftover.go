package cmd

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pacholoamit/songstress-releases/cli/internal/deploy"
	"github.com/pacholoamit/songstress-releases/cli/internal/ui"
)

// errStopped ends an install that stopped after it wrote its files; the
// report above it says what it left, and how to try again or remove it.
var errStopped = errors.New("the install didn't finish: what it left, and how to try again, are above")

// leftover is what was in the install directory before this run wrote
// anything, so a run that stops can say what it left there and how to undo
// it. The installer never deletes anything itself.
type leftover struct {
	dir         string
	composeArgs []string
	rerun       bool            // an update: previous/ holds what it replaced
	madeDir     bool            // the directory wasn't there before
	had         map[string]bool // which of the install's names were there before
}

// installNames are what an install puts in its directory.
func installNames() []string {
	return append([]string{".env", "compose.yaml", "data", deploy.LockName}, overlays...)
}

// before looks at dir before this run writes in it.
func before(dir string, composeArgs []string, rerun bool) leftover {
	l := leftover{dir: dir, composeArgs: composeArgs, rerun: rerun, had: map[string]bool{}}
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		l.madeDir = true
	}
	for _, name := range installNames() {
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			l.had[name] = true
		}
	}
	return l
}

// made is what this run put in the directory that wasn't there, sorted;
// a folder ends in "/".
func (l leftover) made() []string {
	var names []string
	for _, name := range installNames() {
		info, err := os.Lstat(filepath.Join(l.dir, name))
		if l.had[name] || err != nil {
			continue
		}
		if info.IsDir() {
			name += "/"
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// compose is the person's command for the install's stack, from anywhere.
func (l leftover) compose() string {
	return strings.TrimSpace("cd " + l.dir + " && docker compose " + strings.Join(l.composeArgs, " "))
}

// undo says how to stop the stack (running: it was started; else when its
// compose file is there) and how to undo the run: previous/ for an update,
// else what the run made, the directory itself only when it made it.
func (l leftover) undo(running bool) []string {
	var lines []string
	_, err := os.Stat(filepath.Join(l.dir, "compose.yaml"))
	stop := running || err == nil
	if stop {
		lines = append(lines, "  to stop it: "+l.compose()+" down (your data stays in "+filepath.Join(l.dir, "data")+")")
	}
	remove := "  to remove it: "
	if stop {
		remove += "stop it, then "
	}
	switch made := l.made(); {
	case l.rerun:
		lines = append(lines, "  to undo this run: the files it replaced are in "+filepath.Join(l.dir, previousDir)+
			" (README, \"Rolling back\")")
	case l.madeDir:
		lines = append(lines, remove+"delete "+l.dir)
	case len(made) > 0:
		lines = append(lines, remove+"delete "+andList(made)+" from "+l.dir)
	}
	return lines
}

// andList is "a, b and c".
func andList(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// rerunCommand runs this install again.
func rerunCommand(dir string) string {
	if dir == defaultInstallDir() {
		return "songstress install"
	}
	return "songstress install --install-dir " + dir
}

// stopped reports a step that failed after the files were written: what
// failed (Docker's own lines below its first), what the run left and where,
// how to try again, and how to stop and remove it.
func (r *installRun) stopped(l leftover, err error) error {
	first, rest, _ := strings.Cut(err.Error(), "\n")
	fmt.Fprintln(r.out)
	fmt.Fprintln(r.out, ui.Styles.Err.Render("✗ The install stopped: "+first))
	if rest = strings.TrimRight(rest, "\n"); rest != "" {
		fmt.Fprintln(r.out, rest)
	}
	line := func(s string) { fmt.Fprintln(r.out, ui.Styles.Dim.Render(s)) }
	if made := l.made(); len(made) > 0 {
		line("  it left in " + l.dir + ": " + strings.Join(made, ", "))
	}
	line("  to try again: fix that, then run `" + rerunCommand(l.dir) + "`: it keeps what this run wrote, passwords included")
	for _, s := range l.undo(false) {
		line(s)
	}
	return errStopped
}
