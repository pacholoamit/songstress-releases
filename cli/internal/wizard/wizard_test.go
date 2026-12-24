package wizard

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/pacholoamit/songstress-releases/cli/internal/deploy"
)

// TestDeriveSMTPTo pins the post-form recipient derivation the wizard relies on
// (huh's Value() snapshots at build time, so SMTP_TO can't be prefilled from the
// admin email typed during the same form — it must be resolved afterwards).
func TestDeriveSMTPTo(t *testing.T) {
	cases := []struct {
		name       string
		entered    string
		adminEmail string
		skipAdmin  bool
		want       string
	}{
		{"blank inherits typed admin email (generate/choose)", "", "op@example.com", false, "op@example.com"},
		{"blank stays blank in skip mode", "", "op@example.com", true, ""},
		{"explicit recipient wins over admin email", "ops@example.com", "op@example.com", false, "ops@example.com"},
		{"explicit recipient wins even in skip mode", "ops@example.com", "op@example.com", true, "ops@example.com"},
		{"no admin email and no entry stays blank", "", "", false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := deriveSMTPTo(c.entered, c.adminEmail, c.skipAdmin); got != c.want {
				t.Fatalf("deriveSMTPTo(%q, %q, %v) = %q, want %q", c.entered, c.adminEmail, c.skipAdmin, got, c.want)
			}
		})
	}
}

// A port is checked where it's typed: a number, and free on this host.
func TestPortValidator(t *testing.T) {
	inUse := func(p int) bool { return p == 8090 }
	check := portValidator(inUse)
	for in, want := range map[string]string{"8091": "", " 8091 ": "", "8090": "already in use", "http": "port number", "0": "port number", "70000": "port number"} {
		err := check(in)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%q: %v, want %q", in, err, want)
		}
	}
	if err := portValidator(nil)("8090"); err != nil {
		t.Errorf("without a probe any port number goes: %v", err)
	}
}

// The music path comes back absolute, and an install's own VPN stays in the
// answers: the wizard never asks about one.
func TestFinishMakesTheLibraryAbsoluteAndKeepsTheOwnVPN(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, own := range []bool{true, false} {
		st := &state{port: "8090", voicePort: "8093", ownVPN: own}
		a, _, err := finish(st, deploy.Answers{MusicDir: "~/Music", OwnVPN: own}, deploy.Secrets{}, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if a.MusicDir != filepath.Join(home, "Music") {
			t.Errorf("music dir %q is not absolute", a.MusicDir)
		}
		if a.OwnVPN != own {
			t.Errorf("own VPN %v came back %v", own, a.OwnVPN)
		}
	}
	if _, _, err := finish(&state{port: "http", voicePort: "8093"}, deploy.Answers{MusicDir: "/m"}, deploy.Secrets{}, Options{}); err == nil {
		t.Error("a port that isn't a number must be refused")
	}
}

// Jam voice's port lands in the answers, and one that can't serve voice is
// refused where it's typed and again when the form ends: taken over TCP or
// UDP, the dashboard's port as typed above it, or one the container uses.
func TestVoicePort(t *testing.T) {
	a, _, err := finish(&state{port: "8090", voicePort: " 8095 "}, deploy.Answers{MusicDir: "/m"}, deploy.Secrets{}, Options{})
	if err != nil || a.VoicePort != 8095 {
		t.Fatalf("voice port %d, %v", a.VoicePort, err)
	}
	for _, voice := range []string{"9000", "8092", "udp"} {
		if _, _, err := finish(&state{port: "9000", voicePort: voice}, deploy.Answers{MusicDir: "/m"}, deploy.Secrets{}, Options{}); err == nil {
			t.Errorf("voice port %q beside the dashboard's 9000 must be refused", voice)
		}
	}
	st := &state{port: "9000", ownVPN: true}
	check := voicePortValidator(st, func(p int) bool { return p == 8094 })
	for in, want := range map[string]string{"8093": "", "8094": "already in use", "9000": "one of its own", "8000": "gluetun", "x": "port number"} {
		err := check(in)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%q: %v, want %q", in, err, want)
		}
	}
}
