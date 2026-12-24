package cmd

import (
	"fmt"

	"github.com/pacholoamit/songstress-releases/cli/internal/deploy"
)

// runAs settles who Songstress runs as, PUID and PGID. A choice wins over the
// default (whoever runs the installer, or the music folder's owner when that
// is root), and the latest choice wins: this run's --puid and --pgid, each on
// its own; else a PUID and PGID the person wrote in .env themselves; else the
// ones chosen before, which the lock keeps (user 0 too: in rootless Docker the
// container's root is the person who runs it). With no choice at all a is left
// as it is.
func runAs(a *deploy.Answers, f installFlags, prev deploy.Existing, changed func(string) bool) error {
	if uid, gid, ok := prev.OwnRunUser(); ok {
		a.PUID, a.PGID, a.RunAs = uid, gid, true
	} else if l := prev.Lock.Answers; prev.HasLock && l.RunAs {
		a.PUID, a.PGID, a.RunAs = l.PUID, l.PGID, true
	}
	for _, id := range []struct {
		flag  string
		value int
		to    *int
	}{{"puid", f.PUID, &a.PUID}, {"pgid", f.PGID, &a.PGID}} {
		if !changed(id.flag) {
			continue
		}
		if id.value < 0 {
			return fmt.Errorf("--%s %d: a user or group id is 0 or more", id.flag, id.value)
		}
		*id.to, a.RunAs = id.value, true
	}
	return nil
}

// runAsLine is the summary's word on a chosen run user ("" for the default).
func runAsLine(a deploy.Answers) string {
	if !a.RunAs {
		return ""
	}
	return fmt.Sprintf("  runs as user %d, group %d — a re-run keeps it; change it with --puid and --pgid", a.PUID, a.PGID)
}

// dataDirUsable reports whether a data/ owned by owner:group, which the
// installer (running as self) couldn't chown, serves a container run as
// uid:gid. It does when it is theirs already, and when it is the installing
// user's own: the container starts as root and gives its datastore to the
// user it runs as, and in rootless Docker the installing user is the
// container's root. Anyone else's is not the installer's to hand over.
func dataDirUsable(owner, group, uid, gid, self int) bool {
	return (owner == uid && group == gid) || owner == self
}
