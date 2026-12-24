package deploy

import (
	"errors"
	"fmt"
)

// Answers is everything the wizard (or --yes flags) decides. It is persisted
// in the lock file, so it must never contain secrets — those travel in
// Secrets and land only in the generated .env.
type Answers struct {
	InstallDir string `json:"install_dir"`
	MusicDir   string `json:"music_dir"`
	Port       int    `json:"port"`
	// VoicePort is Jam voice's port, UDP and the same TCP port, published on
	// the same number inside the container and out (VOICE_PORT). Zero, as in
	// a lock from before voice, is DefaultVoicePort.
	VoicePort  int    `json:"voice_port,omitempty"`
	TZ         string `json:"tz"`
	PUID       int    `json:"puid"`
	PGID       int    `json:"pgid"`
	Telemetry  bool   `json:"telemetry"`
	AdminEmail string `json:"admin_email,omitempty"`
	// SkipAdminSeed leaves SONGSTRESS_ADMIN_EMAIL/PASSWORD empty so the server
	// generates internal credentials and the first client to connect gets a
	// create-admin setup screen (Songstress is invite-only, no signup).
	SkipAdminSeed bool `json:"skip_admin_seed,omitempty"`
	// SMTP connection details (non-secret) for outbound email — invites,
	// password resets, and notifications. The password is a Secret and never
	// lands here, so these stay lock-file-safe. An empty SMTPHost means email is
	// not configured and no SMTP block is written (compose defaults cover it).
	SMTPHost     string `json:"smtp_host,omitempty"`
	SMTPPort     int    `json:"smtp_port,omitempty"`
	SMTPUsername string `json:"smtp_username,omitempty"`
	SMTPFrom     string `json:"smtp_from,omitempty"`
	SMTPTo       string `json:"smtp_to,omitempty"`
	SMTPStartTLS bool   `json:"smtp_starttls,omitempty"`
	// PublicURL is SONGSTRESS_PUBLIC_URL — the origin a proxy/tunnel serves the
	// app on, for emailed links. Operators usually add it to .env by hand; a
	// re-run carries it over instead of blanking it.
	PublicURL string `json:"public_url,omitempty"`
	// ManagedVPN is true only in a lock an earlier CLI wrote for an install it
	// set up with a VPN (gluetun). This CLI never sets it, so its next lock
	// drops it: the install hears once that Songstress no longer manages one.
	ManagedVPN bool `json:"vpn,omitempty"`
	// OwnVPN: the install directory holds a compose.vpn.yaml, the VPN an
	// earlier CLI set up. Songstress no longer sets up or manages a VPN, so
	// the file is the operator's own: it is never rewritten or removed, and
	// the stack keeps running inside its gluetun, as it did, until they
	// delete it. Found on disk at every run, never persisted.
	OwnVPN bool `json:"-"`
	// ImportData: the install keeps the database of the music server it ran
	// beside until Songstress became one (data/navidrome/navidrome.db). The
	// container reads it, read-only, for its first start's import. Found on
	// disk at every run, never persisted.
	ImportData bool `json:"-"`
	// MemLimit is the SONGSTRESS_MEM_LIMIT written to .env ("" writes none):
	// the one that fits the memory Docker has (MemCeiling), or the person's own
	// (MemLimitOwn). The lock keeps it, so a re-run tells a hand edit from the
	// installer's own (Existing.OwnMemLimit).
	MemLimit    string `json:"mem_limit,omitempty"`
	MemLimitOwn bool   `json:"mem_limit_own,omitempty"`
	// TmpSize is the SONGSTRESS_TMP_SIZE written to .env ("" writes none), by
	// MemLimit's rule: the one that fits inside the installer's ceiling
	// (TmpCeiling), or the person's own (TmpSizeOwn).
	TmpSize    string `json:"tmp_size,omitempty"`
	TmpSizeOwn bool   `json:"tmp_size_own,omitempty"`
	// RunAs: PUID and PGID were chosen (--puid/--pgid, a hand edit of .env,
	// or an answer to the folder check) rather than taken from whoever ran the
	// installer, so a re-run keeps them, user 0 included.
	RunAs bool `json:"run_as,omitempty"`
	// MusicRelabel mounts the music folder with :z, so SELinux lets containers
	// read it: chosen when the folder check found SELinux in the way. A re-run
	// keeps it for the same folder.
	MusicRelabel bool `json:"music_relabel,omitempty"`
}

// VPNOverlay is the compose file of the VPN an earlier CLI set up: the
// operator's own now (Answers.OwnVPN).
const VPNOverlay = "compose.vpn.yaml"

// DefaultVoicePort is Jam voice's port when none is chosen: the server's own
// default (VOICE_PORT in its compose.yaml).
const DefaultVoicePort = 8093

// Ports the container itself listens on. Voice's port is the same number
// inside the container as out, so it must stay off them.
const (
	// dashboardInside is PocketBase's port in the container, whatever host
	// port publishes it.
	dashboardInside = 8090
	// workerInside is the worker's own API in the container (TCP, on
	// 127.0.0.1): voice there gets UDP alone.
	workerInside = 8092
	// gluetunControl is gluetun's control server, in the network namespace
	// Songstress shares with it inside an install's own VPN.
	gluetunControl = 8000
)

// VoicePortProblem says why Jam voice can't have port p beside the dashboard's
// published port (nil when it can). ownVPN: the install runs inside its own
// gluetun (Answers.OwnVPN), whose network voice shares.
func VoicePortProblem(p, dashboard int, ownVPN bool) error {
	switch {
	case p < 1 || p > 65535:
		return errors.New("use a port from 1 to 65535")
	case p == dashboard:
		return fmt.Errorf("%d is the dashboard's port: Jam voice needs one of its own", p)
	case p == dashboardInside:
		return fmt.Errorf("%d is the dashboard's own port inside the container: pick another", p)
	case p == workerInside:
		return fmt.Errorf("%d is Songstress's worker inside the container (voice there would get UDP alone): pick another", p)
	case ownVPN && p == gluetunControl:
		return fmt.Errorf("%d is gluetun's control server, which voice shares a network with inside your VPN: pick another", p)
	}
	return nil
}

// Secrets are generated (or user-supplied for SMTP) at install time and
// written ONLY to .env. A re-run reads them back from the existing .env and
// keeps them: the app admin is created once, with the first password, so a
// rotated one would only lock them out.
type Secrets struct {
	AdminPassword string
	SMTPPassword  string
	// Extra is what the operator added to .env by hand (LOG_LEVEL,
	// SPOTIFY_CLIENT_SECRET, …), written back unchanged by a re-run. It can hold
	// credentials, so it travels with the secrets and never reaches compose.
	Extra map[string]string
}

// ProviderKeys are the acquisition providers' credentials the server reads.
// The image carries working values; a non-empty one in .env overrides it. They live in .env as the operator's own settings (Secrets.Extra) and are
// never embedded here.
var ProviderKeys = []string{
	"SONGSTRESS_COMMUNITY_API_KEY",
	"SONGSTRESS_QOBUZ_APP_ID",
	"SONGSTRESS_QOBUZ_APP_SECRET",
}

// Hidden stands in for every secret in a rendering meant to be shown.
const Hidden = "<hidden>"

// Redacted is s with every value replaced by Hidden (an empty one stays
// empty, so Generate validates it the same way): what a dry run renders, so
// it shows the files without printing a password or key — on a re-run those
// are the live ones.
func (s Secrets) Redacted() Secrets {
	hide := func(v string) string {
		if v == "" {
			return ""
		}
		return Hidden
	}
	r := Secrets{
		AdminPassword: hide(s.AdminPassword),
		SMTPPassword:  hide(s.SMTPPassword),
	}
	if s.Extra != nil {
		r.Extra = make(map[string]string, len(s.Extra))
		for key, value := range s.Extra {
			r.Extra[key] = hide(value)
		}
	}
	return r
}
