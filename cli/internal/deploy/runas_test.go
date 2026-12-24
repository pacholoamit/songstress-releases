package deploy

import (
	"strings"
	"testing"
)

// A PUID and PGID the person wrote in .env themselves differ from the ones the
// lock says the installer wrote; without a lock there is nothing to tell them
// apart by.
func TestOwnRunUser(t *testing.T) {
	lock := Lock{Answers: Answers{PUID: 1000, PGID: 1000}}
	env := func(uid, gid string) map[string]string { return map[string]string{"PUID": uid, "PGID": gid} }
	cases := []struct {
		name     string
		prev     Existing
		uid, gid int
		ok       bool
	}{
		{"the installer's own", Existing{HasLock: true, Lock: lock, Env: env("1000", "1000")}, 0, 0, false},
		{"both edited", Existing{HasLock: true, Lock: lock, Env: env("1001", "1002")}, 1001, 1002, true},
		{"the group edited", Existing{HasLock: true, Lock: lock, Env: env("1000", "100")}, 1000, 100, true},
		{"user 0 written by hand", Existing{HasLock: true, Lock: lock, Env: env(" 0", "0 ")}, 0, 0, true},
		{"not a number", Existing{HasLock: true, Lock: lock, Env: env("me", "1000")}, 0, 0, false},
		{"no lock", Existing{Env: env("1001", "1001")}, 0, 0, false},
		{"a fresh install", Existing{}, 0, 0, false},
	}
	for _, c := range cases {
		uid, gid, ok := c.prev.OwnRunUser()
		if ok != c.ok || (ok && (uid != c.uid || gid != c.gid)) {
			t.Errorf("%s: %d:%d %v, want %d:%d %v", c.name, uid, gid, ok, c.uid, c.gid, c.ok)
		}
	}
}

// A chosen run user reaches .env through the template, user 0 too, and says
// it was chosen; the compose hands PUID and PGID to the container.
func TestEnvWritesAChosenRunUser(t *testing.T) {
	m, _ := LoadManifest()
	a := baseAnswers()
	a.PUID, a.PGID, a.RunAs = 0, 0, true
	r, err := Generate(a, fixedSecrets(), m)
	if err != nil {
		t.Fatal(err)
	}
	env := string(r.Files[".env"])
	mustContain(t, env, "# Songstress runs as this user and group, chosen for it: a re-run keeps them.\nPUID=0\nPGID=0\n")
	compose := string(r.Files["compose.yaml"])
	mustContain(t, compose, "- PUID=${PUID}")
	mustContain(t, compose, "- PGID=${PGID}")
	a.RunAs = false
	r, _ = Generate(a, fixedSecrets(), m)
	if strings.Contains(string(r.Files[".env"]), "chosen for it") {
		t.Error("the default run user isn't said to be chosen")
	}
}

// :z reaches the music line only when chosen.
func TestComposeRelabelsTheMusicFolderWhenChosen(t *testing.T) {
	m, _ := LoadManifest()
	a := baseAnswers()
	a.MusicRelabel = true
	r, err := Generate(a, fixedSecrets(), m)
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, string(r.Files["compose.yaml"]), "- ${MUSIC_DIR}:/music:z\n")
	a.MusicRelabel = false
	r, _ = Generate(a, fixedSecrets(), m)
	mustContain(t, string(r.Files["compose.yaml"]), "- ${MUSIC_DIR}:/music\n")
}
