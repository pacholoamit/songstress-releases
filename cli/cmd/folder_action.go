package cmd

import (
	"cmp"
	"fmt"

	"github.com/pacholoamit/songstress-releases/cli/internal/deploy"
	"github.com/pacholoamit/songstress-releases/cli/internal/probe"
)

// What to do about an answer, in the installer's words where the server's
// don't fit an install: the server tells someone who runs Songstress from a
// compose.yaml to edit it or the .env beside it, and to run docker compose up.
// Neither file exists before the first install, the installer rewrites both on
// every run, and it makes several of the fixes itself, as offers. Asked, the
// offers stand in for the action; with --yes, the action says which flag to
// run the installer again with.
const (
	fixChmod     = "Let %s read it: %schmod -R a+rX %s (it adds read access for every user on this machine, and removes none)."
	fixSystemYes = "Run the installer again with --music-dir set to the music folder inside it."
	fixFolderAsk = "Choose the folder that holds your music, below, or put your music in this one and check again."
	fixFolderYes = "To use the folder that holds your music, run the installer again with --music-dir set to it."
	fixLinksAsk  = "Choose the folder the links lead to, below, not the folder that holds the links."
	fixLinksYes  = "To use the folder the links lead to, run the installer again with --music-dir set to it."
	fixLabelYes  = "To let containers read it, run the installer again without --yes and choose to add :z."
	fixRootYes   = "To run Songstress as user 0, run the installer again with --puid 0 --pgid 0: in rootless Docker user 0 is you, not this machine's root."
	fixShareYes  = "To run Songstress as the share's owner, run the installer again with --puid %d --pgid %d."
)

// action is the line that says what to do about ans ("" when the offers say
// it). The server's own, unless it says to edit the install's files, or to
// use sudo where the installer knows who may run chmod.
func (c *folderCheck) action(a deploy.Answers, ans probe.Answer) string {
	f := ans.Facts
	asked := c.ask != nil
	if systemRefusal(a, ans) != "" {
		return pick(asked, "", fixSystemYes)
	}
	switch f.Fix {
	case "chmod":
		return c.chmodLine("Songstress", cmp.Or(f.HostFolder, a.MusicDir))
	case "music_dir", "volume":
		return pick(asked, fixFolderAsk, fixFolderYes)
	case "real_folder":
		return pick(asked, fixLinksAsk, fixLinksYes)
	case "selinux_label":
		return pick(asked, "", fixLabelYes)
	case "puid_root":
		return pick(asked, "", fixRootYes)
	case "share_owner":
		if f.OwnerUID != nil && f.OwnerGID != nil {
			return pick(asked, "", fmt.Sprintf(fixShareYes, *f.OwnerUID, *f.OwnerGID))
		}
	}
	return ans.Action
}

func pick(asked bool, ask, yes string) string {
	if asked {
		return ask
	}
	return yes
}

// chmodLine says how to let who read dir: with sudo only when the installing
// user may not run chmod on it (root, or its owner, may).
func (c *folderCheck) chmodLine(who, dir string) string {
	sudo := "sudo "
	if c.mayChmod(dir) {
		sudo = ""
	}
	return fmt.Sprintf(fixChmod, who, sudo, dir)
}

// systemRefusal says which system folder the installer won't change for ans's
// fix ("" when none): chmod -R a+rX on one makes everything in it readable by
// every user (keys, mail), and :z on one stops the system reading it.
func systemRefusal(a deploy.Answers, ans probe.Answer) string {
	switch ans.Facts.Fix {
	case "chmod":
		for _, dir := range []string{a.MusicDir, ans.Facts.HostFolder} {
			if dir != "" && systemFolder(dir) {
				return fmt.Sprintf(systemNoMod, dir)
			}
		}
	case "selinux_label":
		if systemFolder(a.MusicDir) {
			return fmt.Sprintf(systemNoZ, a.MusicDir)
		}
	}
	return ""
}
