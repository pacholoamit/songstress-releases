package cmd

import (
	"strings"
	"testing"

	"github.com/pacholoamit/songstress-releases/cli/internal/deploy"
)

const mib = int64(1) << 20

// Under 2 GB the installer says, in plain words and before anything starts,
// that a large first import may not finish, and goes on. With more, or when
// Docker didn't say, it says nothing.
func TestASmallDockerIsWarnedAndTheInstallGoesOn(t *testing.T) {
	w := memoryWarning(1900 * mib)
	for _, want := range []string{"Docker has only 1.9 GB of memory", "a large first import may not finish",
		"Settings ▸ Resources", "the install goes on"} {
		if !strings.Contains(w, want) {
			t.Errorf("warning %q lacks %q", w, want)
		}
	}
	for _, total := range []int64{0, 2048 * mib, 8192 * mib} {
		if w := memoryWarning(total); w != "" {
			t.Errorf("%d bytes: no warning wanted, got %q", total, w)
		}
	}
}

// The summary says the ceiling, whose it is, and how to change it.
func TestTheSummarySaysTheCeilingAndHowToChangeIt(t *testing.T) {
	a := deploy.Answers{InstallDir: "/srv/songstress", MusicDir: "/srv/music", Port: 8090, VoicePort: 8093,
		AdminEmail: "me@x.y", MemLimit: "3g"}
	var out strings.Builder
	printSummary(&out, a, outcome{dockerMemory: 4096 * mib})
	for _, want := range []string{"memory: Songstress may use up to 3g (Docker has 4.0 GB)",
		"SONGSTRESS_MEM_LIMIT in /srv/songstress/.env", "re-run `songstress install --install-dir /srv/songstress --yes`",
		"a re-run keeps your own"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("summary lacks %q:\n%s", want, out.String())
		}
	}
	out.Reset()
	a.MemLimit, a.MemLimitOwn = "6g", true
	printSummary(&out, a, outcome{dockerMemory: 8192 * mib, defaultDir: true})
	if !strings.Contains(out.String(), "memory: Songstress may use up to 6g, your own SONGSTRESS_MEM_LIMIT in /srv/songstress/.env (a re-run keeps it)") {
		t.Errorf("an own ceiling is said as theirs:\n%s", out.String())
	}
	out.Reset()
	a.MemLimit, a.MemLimitOwn = "4g", false
	printSummary(&out, a, outcome{})
	if !strings.Contains(out.String(), "up to 4g (Docker didn't say how much memory it has)") {
		t.Errorf("an unknown size is said:\n%s", out.String())
	}
}
