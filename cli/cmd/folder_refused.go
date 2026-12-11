package cmd

import (
	"errors"
	"fmt"
	"strings"
	"syscall"

	"github.com/pacholoamit/songstress-releases/cli/internal/deploy"
	"github.com/pacholoamit/songstress-releases/cli/internal/probe"
	"github.com/pacholoamit/songstress-releases/cli/internal/ui"
)

// Docker refused the music folder (probe.Refused): the check's container
// never started, and Songstress, started the same way, couldn't either. These
// are the installer's own words for it: the server never sees this folder.
const (
	refusedHeadline = "Docker can't open your music folder."
	refusedSentence = "Docker refused to open %s for Songstress (it said: %s), so Songstress can't read anything in it, and can't start with it."
	// On a Mac, Docker Desktop opens a folder only when macOS lets it (its
	// privacy settings guard Desktop, Documents, Downloads and removable
	// drives) and when the folder is in its file sharing (Settings ▸
	// Resources ▸ File sharing, as Docker's documentation names it). Neither
	// was tried on a real Mac: they are said on any refusal there.
	refusedPrivacy = "If it is in Desktop, Documents or Downloads, or on a removable drive, macOS may be keeping Docker out: open System Settings ▸ Privacy & Security, allow Docker under Files and Folders or Full Disk Access, then restart Docker Desktop."
	refusedSharing = "Docker Desktop opens only the folders listed in its Settings ▸ Resources ▸ File sharing, and what is inside them: add this one there if it isn't."
	goOnRefused    = "Go on anyway: the install is written, but Songstress can't start until Docker can open the folder"
	goingOnRefused = "Going on: the install is written next, and Songstress can't start until Docker can open the folder."
)

// errFolderRefused ends a --yes install whose music folder Docker refused:
// starting it could only fail.
var errFolderRefused = errors.New("not installing: Docker can't open your music folder, so Songstress couldn't start " +
	"(above: what to do); fix it, then run the installer again — this run wrote nothing")

// chmodFixes: Docker's reason is the folder's permissions keeping its file
// sharing out, which chmod fixes: "permission denied", or "file exists", which
// Docker Desktop said instead for a folder it had open a minute before (on a
// Mac: mode 000 again just after a chmod let it in; half an hour later it said
// "permission denied" again).
func chmodFixes(reason string) bool {
	return reason == syscall.EACCES.Error() || reason == syscall.EEXIST.Error()
}

// showRefused says that Docker refused dir, why, and what fixes it.
func (c *folderCheck) showRefused(dir, reason string) {
	c.say(ui.Styles.Warn.Render, refusedHeadline)
	lines := []string{fmt.Sprintf(refusedSentence, dir, strings.TrimSuffix(reason, "."))}
	if chmodFixes(reason) && !systemFolder(dir) {
		lines = append(lines, c.chmodLine("Docker", dir))
	}
	if c.mac {
		lines = append(lines, refusedPrivacy)
	}
	if c.mac || strings.HasPrefix(reason, probe.MountsDenied) {
		lines = append(lines, refusedSharing)
	}
	for _, line := range lines {
		fmt.Fprintln(c.out, "  "+line)
	}
}

// refusedOffers: chmod when the folder's permissions keep Docker out and the
// installer may run it, and always another folder.
func (c *folderCheck) refusedOffers(a deploy.Answers, reason string) []offer {
	var offers []offer
	if chmodFixes(reason) {
		if systemFolder(a.MusicDir) {
			c.say(ui.Styles.Warn.Render, fmt.Sprintf(systemNoMod, a.MusicDir))
		} else if c.mayChmod(a.MusicDir) {
			offers = append(offers, c.chmodOffer(a.MusicDir))
		}
	}
	return append(offers, offer{anotherDir, c.newFolder})
}
