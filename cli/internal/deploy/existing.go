package deploy

import (
	"bufio"
	"bytes"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// Existing is what an earlier `songstress install` left in a directory. A
// re-run must build on it, never over it: the app admin is created once, so
// regenerating its password only locks the operator out — the old installer
// did exactly that, and printed the new, wrong password as the one to sign in
// with.
type Existing struct {
	Lock    Lock
	HasLock bool
	// Env is the previous .env (nil when there is none).
	Env map[string]string
	// OwnVPN: the directory holds a compose.vpn.yaml (Answers.OwnVPN).
	OwnVPN bool
}

// LoadExisting reads dir's lock and .env, and looks for its own VPN; all are
// optional.
func LoadExisting(dir string) (Existing, error) {
	var e Existing
	var err error
	if e.Lock, e.HasLock, err = ReadLock(dir); err != nil {
		return e, err
	}
	if _, err := os.Stat(filepath.Join(dir, VPNOverlay)); err == nil {
		e.OwnVPN = true
	} else if !errors.Is(err, fs.ErrNotExist) {
		return e, err
	}
	b, err := os.ReadFile(filepath.Join(dir, ".env"))
	if errors.Is(err, fs.ErrNotExist) {
		return e, nil
	}
	if err != nil {
		return e, err
	}
	e.Env = ParseEnv(b)
	return e, nil
}

// Found reports whether dir already holds an install.
func (e Existing) Found() bool { return e.HasLock || e.Env != nil }

// OwnRunUser is a PUID and PGID the person wrote in .env themselves: ones that
// differ from those the lock says the installer wrote. Without a lock there is
// nothing to tell them apart by (ok false).
func (e Existing) OwnRunUser() (uid, gid int, ok bool) {
	if !e.HasLock {
		return 0, 0, false
	}
	uid, errU := strconv.Atoi(strings.TrimSpace(e.Env["PUID"]))
	gid, errG := strconv.Atoi(strings.TrimSpace(e.Env["PGID"]))
	if errU != nil || errG != nil || uid < 0 || gid < 0 {
		return 0, 0, false
	}
	l := e.Lock.Answers
	return uid, gid, uid != l.PUID || gid != l.PGID
}

// Secrets returns the secrets the earlier install generated or was given, and
// the settings the operator added to its .env by hand.
func (e Existing) Secrets() Secrets {
	return Secrets{
		AdminPassword: e.Env["SONGSTRESS_ADMIN_PASSWORD"],
		SMTPPassword:  e.Env["SMTP_PASSWORD"],
		Extra:         e.extras(),
	}
}

// retiredKeys were written by earlier releases of this CLI, or by hand from
// its README, for what it no longer generates or the server no longer reads:
// Tailscale, the Antra download route the server dropped, the Discovery
// side-car, the music server that ran beside Songstress until Songstress
// became one (its data stays in data/navidrome for the first start's import),
// and the VPN's exit rotation and egress switch. A re-run drops them rather
// than keeping them as the operator's own; the .env it replaces is kept in
// previous/.
var retiredKeys = map[string]bool{
	"TS_AUTHKEY":               true,
	"SONGSTRESS_ANTRA_API_KEY": true,
	"AUDIOMUSE_API_TOKEN":      true,
	"AUDIOMUSE_PASSWORD":       true,
	"AUDIOMUSE_DB_PASSWORD":    true,
	"NAVIDROME_PASSWORD":       true,
	"NAVIDROME_URL":            true,
	"NAVIDROME_USERNAME":       true,
	"NAVIDROME_PUBLIC_URL":     true,
	"NAVIDROME_PORT":           true,
	"GLUETUN_URL":              true,
	"GLUETUN_API_KEY":          true,
	"ROTATE_AFTER_FAILS":       true,
	"MAX_ROTATIONS":            true,
	"SONGSTRESS_PB_EGRESS":     true,
}

// vpnKeys are the settings of the VPN an earlier CLI set up, which its
// compose.vpn.yaml reads. While the install keeps that file they are the
// operator's own, carried over like any other; once the file is gone a
// re-run drops them with it.
var vpnKeys = map[string]bool{
	"VPN_SERVICE_PROVIDER":  true,
	"WIREGUARD_PRIVATE_KEY": true,
	"WIREGUARD_ADDRESSES":   true,
	"LAN_SUBNET":            true,
	"GLUETUN_MEM_LIMIT":     true,
	"GLUETUN_CPUS":          true,
}

// HadMusicServer reports an install that ran Songstress beside a separate
// music server: its .env holds that server's sign-in. Its first start on this
// release imports what each listener kept there.
func (e Existing) HadMusicServer() bool {
	return e.Env["NAVIDROME_PASSWORD"] != "" || e.Env["NAVIDROME_URL"] != ""
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// templateKeys are the keys env.tmpl writes, in any mode. Every other key in a
// previous .env was added by hand.
var templateKeys = sync.OnceValue(func() map[string]bool {
	b, _ := tmplFS.ReadFile("templates/env.tmpl") // embedded: can't fail
	keys := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		if key, _, ok := strings.Cut(line, "="); ok && envName.MatchString(key) {
			keys[key] = true
		}
	}
	return keys
})

// extras are the settings in the previous .env that the template doesn't
// write: the operator's own (nil when there are none).
func (e Existing) extras() map[string]string {
	var out map[string]string
	for key, value := range e.Env {
		if templateKeys()[key] || retiredKeys[key] || (vpnKeys[key] && !e.OwnVPN) || !envName.MatchString(key) {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[key] = value
	}
	return out
}

// VoicePort is the Jam voice port the install has: the VOICE_PORT in its .env
// (what its stack publishes, even when edited by hand since), else its lock's,
// else 0 — an install from before voice.
func (e Existing) VoicePort() int {
	if p, err := strconv.Atoi(strings.TrimSpace(e.Env["VOICE_PORT"])); err == nil && p > 0 && p < 65536 {
		return p
	}
	return e.Lock.Answers.VoicePort
}

// MergeSecrets keeps every secret the earlier install already has, so a
// re-run changes nothing a running stack depends on. `given` wins only where a
// new value is legitimately the operator's to change: the SMTP password. The app admin's password never changes once set. The
// operator's own settings are carried over, and one given again (a provider
// key from the installer's environment) takes the new value.
func MergeSecrets(prev, given Secrets) Secrets {
	keep := func(old, new string) string {
		if old != "" {
			return old
		}
		return new
	}
	replace := func(old, new string) string {
		if new != "" {
			return new
		}
		return old
	}
	return Secrets{
		AdminPassword: keep(prev.AdminPassword, given.AdminPassword),
		SMTPPassword:  replace(prev.SMTPPassword, given.SMTPPassword),
		Extra:         mergeExtra(prev.Extra, given.Extra),
	}
}

// mergeExtra is prev with every non-empty value in given laid over it.
func mergeExtra(prev, given map[string]string) map[string]string {
	if len(given) == 0 {
		return prev
	}
	out := make(map[string]string, len(prev)+len(given))
	maps.Copy(out, prev)
	for key, value := range given {
		if value != "" {
			out[key] = value
		}
	}
	return out
}

// ParseEnv reads KEY=VALUE lines the way compose does for the values this
// installer writes (see quoteEnv): comments and blank lines skipped, an
// `export ` prefix tolerated, quoting undone, and a ` #` comment after an
// unquoted value dropped.
func ParseEnv(b []byte) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		out[strings.TrimSpace(key)] = unquoteEnv(strings.TrimSpace(value))
	}
	return out
}
