package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pacholoamit/songstress-releases/cli/internal/deploy"
	"github.com/pacholoamit/songstress-releases/cli/internal/preflight/preflighttest"
)

// stoppedAtUp runs a fresh install into dir whose `docker compose up` fails
// as it did on a Mac for a folder Docker refused (the person chose to go on).
func stoppedAtUp(t *testing.T, dir string) (string, error) {
	t.Helper()
	m, err := deploy.LoadManifest()
	if err != nil {
		t.Fatal(err)
	}
	s := &preflighttest.Script{Rules: []preflighttest.Rule{
		{Contains: "image inspect", Replies: []preflighttest.Reply{{Out: "sha256:1"}}},
		{Contains: probeCmd, Replies: []preflighttest.Reply{answerLine(t, "ok.json")}},
		{Contains: " up -d ", Replies: []preflighttest.Reply{{Err: preflighttest.Exit(1),
			Out: " Container songstress Created \n Container songstress Starting \nError response from daemon: error while creating mount source path '/host_mnt/srv/music': mkdir /host_mnt/srv/music: permission denied"}}},
		{Contains: "compose.yaml pull", Replies: []preflighttest.Reply{{}}},
	}}
	var out strings.Builder
	r := &installRun{out: &out, run: s.Run, m: m, image: m.Images["songstress"], pinned: m.Images["songstress"]}
	a := deploy.Answers{InstallDir: dir, MusicDir: "/srv/music", Port: 8090, VoicePort: deploy.DefaultVoicePort, TZ: "UTC",
		PUID: os.Getuid(), PGID: os.Getgid(), AdminEmail: "a@b.c", MemLimit: "2g", TmpSize: "1g"}
	err = r.apply(context.Background(), a, deploy.Secrets{AdminPassword: "admin-7f3k-long"})
	if strings.Contains(out.String(), "admin-7f3k-long") {
		t.Error("the report printed the admin password")
	}
	return out.String(), err
}

// A step that fails after the files are written says what it left and
// where, how to try again, and how to stop and remove it, and deletes
// nothing itself. A directory the run made is removed whole; one that was
// there before loses only what the run put in it.
func TestAStepThatFailsSaysWhatItLeft(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "songstress")
	out, err := stoppedAtUp(t, dir)
	if !errors.Is(err, errStopped) {
		t.Fatalf("apply: %v", err)
	}
	for _, want := range []string{
		"✗ The install stopped: docker compose up failed: exit status 1\n",
		"mkdir /host_mnt/srv/music: permission denied\n",
		"  it left in " + dir + ": .env, compose.yaml, data/, songstress.lock.json\n",
		"  to try again: fix that, then run `songstress install --install-dir " + dir + "`: it keeps what this run wrote, passwords included\n",
		"  to stop it: cd " + dir + " && docker compose -f compose.yaml down (your data stays in " + dir + "/data)\n",
		"  to remove it: stop it, then delete " + dir + "\n",
	} {
		mustSay(t, out, want)
	}
	for _, name := range []string{".env", "compose.yaml", "data", deploy.LockName} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}

	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	out, _ = stoppedAtUp(t, dir)
	mustSay(t, out, "  it left in "+dir+": .env, compose.yaml, songstress.lock.json\n")
	mustSay(t, out, "  to remove it: stop it, then delete .env, compose.yaml and songstress.lock.json from "+dir+"\n")
	mustNotSay(t, out, "delete "+dir+"\n", "data/")
	if b, err := os.ReadFile(filepath.Join(dir, "notes.txt")); err != nil || string(b) != "mine" {
		t.Errorf("notes.txt: %q %v", b, err)
	}
}
