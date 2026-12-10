package deploy

import (
	"strings"
	"testing"
)

const (
	gib = int64(1) << 30
	mib = int64(1) << 20
)

// The ceiling is the smaller of 4g and about three quarters of the memory
// Docker has, in whole steps of 256 MiB, written the way both Docker and the
// container's own scripts read a size (a whole number and m or g). Docker not
// answering keeps Songstress's own default.
func TestMemCeilingFitsWhatDockerHas(t *testing.T) {
	cases := []struct {
		name  string
		total int64
		want  string
	}{
		{"Docker didn't say", 0, "4g"},
		{"a large server", 64 * gib, "4g"},
		{"a 16 GB Mac's Docker Desktop VM", 8217473024, "4g"},
		{"three quarters above 4g", 6 * gib, "4g"},
		{"a 4 GB VM", 4 * gib, "3g"},
		{"a 4 GB board", 3976 * mib, "2816m"},
		{"a 2 GB board", 1900 * mib, "1280m"},
		{"1 GB", 1 * gib, "768m"},
		{"never under 256m", 300 * mib, "256m"},
	}
	for _, c := range cases {
		if got := MemCeiling(c.total); got != c.want {
			t.Errorf("%s (%d bytes): %q, want %q", c.name, c.total, got, c.want)
		}
	}
}

// Under 2 GB a large first import may not finish: the installer warns. An
// unknown size is no reason to.
func TestSmallMemory(t *testing.T) {
	for total, want := range map[int64]bool{0: false, 1900 * mib: true, 2*gib - 1: true, 2 * gib: false, 8 * gib: false} {
		if got := SmallMemory(total); got != want {
			t.Errorf("SmallMemory(%d) = %v, want %v", total, got, want)
		}
	}
}

// A ceiling the person set themselves survives a re-run: one in .env that the
// lock doesn't name as the installer's (a hand edit, or one added by hand
// before the installer wrote any), and one a re-run already kept as theirs.
// The installer's own is worked out again, so a Docker given more memory gets
// a higher one; a line deleted from .env goes back to the installer's.
func TestAPersonsOwnCeilingIsKept(t *testing.T) {
	installer := Lock{Answers: Answers{MemLimit: "3g"}}
	theirs := Lock{Answers: Answers{MemLimit: "6g", MemLimitOwn: true}}
	env := func(v string) map[string]string { return map[string]string{"SONGSTRESS_MEM_LIMIT": v} }
	cases := []struct {
		name string
		prev Existing
		want string
	}{
		{"a fresh install", Existing{}, ""},
		{"added by hand before the installer wrote one", Existing{HasLock: true, Env: env("6g")}, "6g"},
		{"the installer's own", Existing{HasLock: true, Lock: installer, Env: env("3g")}, ""},
		{"edited since", Existing{HasLock: true, Lock: installer, Env: env("5g")}, "5g"},
		{"kept as theirs by a re-run", Existing{HasLock: true, Lock: theirs, Env: env("6g")}, "6g"},
		{"the line deleted", Existing{HasLock: true, Lock: theirs, Env: map[string]string{}}, ""},
		{"an .env with no lock", Existing{Env: env(" 2g ")}, "2g"},
	}
	for _, c := range cases {
		if got := c.prev.OwnMemLimit(); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		value, own := MemLimitFor(c.prev, 4*gib)
		if c.want != "" && (value != c.want || !own) {
			t.Errorf("%s: MemLimitFor = %q (own %v), want theirs, %q", c.name, value, own, c.want)
		}
		if c.want == "" && (value != "3g" || own) {
			t.Errorf("%s: MemLimitFor = %q (own %v), want the installer's 3g", c.name, value, own)
		}
	}
}

// .env carries the ceiling, saying whose it is; a hand-added one is no longer
// one of "your settings" as well, or it would be written twice.
func TestEnvWritesTheMemoryCeiling(t *testing.T) {
	m, _ := LoadManifest()
	render := func(mut func(*Answers)) string {
		a := baseAnswers()
		mut(&a)
		r, err := Generate(a, fixedSecrets(), m)
		if err != nil {
			t.Fatal(err)
		}
		return string(r.Files[".env"])
	}
	computed := render(func(a *Answers) { a.MemLimit = "3g" })
	mustContain(t, computed, "\nSONGSTRESS_MEM_LIMIT=3g\n")
	mustContain(t, computed, "three quarters of the memory Docker has")
	own := render(func(a *Answers) { a.MemLimit, a.MemLimitOwn = "6g", true })
	mustContain(t, own, "\nSONGSTRESS_MEM_LIMIT=6g\n")
	mustContain(t, own, "yours")
	if strings.Contains(render(func(a *Answers) { a.MemLimit = "" }), "SONGSTRESS_MEM_LIMIT=") {
		t.Error("no ceiling chosen, no line: the compose's own default stands")
	}
	prev := Existing{HasLock: true, Env: map[string]string{"SONGSTRESS_MEM_LIMIT": "6g", "LOG_LEVEL": "DEBUG"}}
	if _, ok := prev.Secrets().Extra["SONGSTRESS_MEM_LIMIT"]; ok {
		t.Error("the ceiling is written by the template: it must not come back among the hand-added settings too")
	}
}
