package cmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/pacholoamit/songstress-releases/cli/internal/deploy"
	"github.com/pacholoamit/songstress-releases/cli/internal/execute"
	"github.com/pacholoamit/songstress-releases/cli/internal/preflight"
	"github.com/pacholoamit/songstress-releases/cli/internal/probe"
	"github.com/pacholoamit/songstress-releases/cli/internal/ui"
	"github.com/pacholoamit/songstress-releases/cli/internal/wizard"
)

// folderAsker asks what to do when Songstress can't read the music folder.
type folderAsker interface {
	// choose returns the index of the option chosen.
	choose(title string, options []string) (int, error)
	// folder asks for the music folder again.
	folder(current string) (string, error)
}

type wizardAsker struct{}

func (wizardAsker) choose(title string, options []string) (int, error) {
	return wizard.Choose(title, options)
}
func (wizardAsker) folder(current string) (string, error) { return wizard.AskMusicDir(current) }

// The check's own lines. The server's words (headline, sentence, action) are
// shown as they come; these say what the installer does about them.
const (
	askTitle     = "What now? You can always go on, and fix it later."
	checkAgain   = "Check again (after you fix it yourself)"
	goOn         = "Go on without fixing it"
	goingOn      = "Going on without fixing it: Songstress starts anyway, and says the same in the app until it is fixed."
	goingOnYes   = "Going on (--yes): Songstress starts anyway, and says the same in the app until it is fixed."
	anotherDir   = "Choose another music folder"
	runAsRoot    = "Run Songstress as user 0, group 0: in rootless Docker that is you, not this machine's root"
	couldNotRun  = "The check of your music folder could not run: %s. The install goes on."
	systemNoZ    = "%s is a system folder: the installer won't add :z to it."
	systemNoMod  = "%s is a system folder: the installer won't run chmod on it."
	chmodOffer   = "Let every user on this machine read it: run chmod -R a+rX %s now (it adds read access for all of them, and removes none)"
	chmodFailed  = "chmod didn't finish: %s"
	relabelOffer = "Add :z to the music line: Docker relabels %s and what is in it, so containers may read it (SELinux)"
	ownerOffer   = "Run Songstress as the folder's owner: user %d, group %d"
	shareOffer   = "Run Songstress as user %d, group %d, who own the share"
)

// folderCheck checks the music folder with the image's own probe before the
// first start, shows its answer, and offers what the installer can do about
// it. Nothing repeats by itself: the check runs again only after the person
// chose a fix or "check again", and they can always go on.
type folderCheck struct {
	out   io.Writer
	run   preflight.Runner
	ask   folderAsker // nil: never ask (--yes, or no terminal)
	image string
	euid  int
	// owner is the owner of a folder on this machine.
	owner func(path string) (uid int, ok bool)
	// mac: Docker here is Docker Desktop for Mac.
	mac bool
}

// offer is one thing the installer can do about an answer.
type offer struct {
	label string
	apply func(a *deploy.Answers) error
}

func (c *folderCheck) say(style func(...string) string, line string) {
	fmt.Fprintln(c.out, style("• "+line))
}

// settle checks a's music folder as a's run user, and changes a as the
// person chooses.
func (c *folderCheck) settle(a *deploy.Answers) error {
	for {
		res := probe.Run(c.run, probe.Request{Image: c.image, MusicDir: a.MusicDir, PUID: a.PUID, PGID: a.PGID,
			Relabel: a.MusicRelabel})
		var again bool
		var err error
		switch {
		case res.Kind == probe.Unsupported:
			return nil
		case res.Kind == probe.Failed:
			c.say(ui.Styles.Warn.Render, fmt.Sprintf(couldNotRun, strings.TrimSuffix(res.Detail, ".")))
			return nil
		case res.Kind == probe.Refused:
			c.showRefused(a.MusicDir, res.Detail)
			again, err = c.act(a, func() []offer { return c.refusedOffers(*a, res.Detail) }, true)
		case res.Answer.Readable():
			c.say(ui.Styles.Ok.Render, res.Answer.Headline)
			return nil
		default:
			c.show(*a, res.Answer)
			again, err = c.act(a, func() []offer { return c.offers(*a, res.Answer) }, false)
		}
		if err != nil || !again {
			return err
		}
	}
}

// show prints the server's headline and sentence exactly as it wrote them,
// a system folder the fix would change, and what to do.
func (c *folderCheck) show(a deploy.Answers, ans probe.Answer) {
	c.say(ui.Styles.Warn.Render, ans.Headline)
	if ans.Sentence != "" {
		fmt.Fprintln(c.out, "  "+ans.Sentence)
	}
	if no := systemRefusal(a, ans); no != "" {
		c.say(ui.Styles.Warn.Render, no)
	}
	if line, command := c.action(a, ans); line != "" {
		printAction(c.out, line, command)
	}
}

// act asks what to do about a folder Songstress can't use, with the fixes
// fixes makes, and does it; again is whether to check again. refused: Docker
// refused the folder, so Songstress can't start with it: --yes stops, and
// going on says so.
func (c *folderCheck) act(a *deploy.Answers, fixes func() []offer, refused bool) (again bool, err error) {
	goOnLabel, goingOnLine := goOn, goingOn
	if refused {
		goOnLabel, goingOnLine = goOnRefused, goingOnRefused
	}
	if c.ask == nil {
		if refused {
			return false, errFolderRefused
		}
		c.say(ui.Styles.Dim.Render, goingOnYes)
		return false, nil
	}
	offers := fixes()
	options := make([]string, 0, len(offers)+2)
	for _, o := range offers {
		options = append(options, o.label)
	}
	i, err := c.ask.choose(askTitle, append(options, checkAgain, goOnLabel))
	switch {
	case err != nil:
		return false, err
	case i < len(offers):
		if err := offers[i].apply(a); err != nil {
			c.say(ui.Styles.Warn.Render, err.Error())
		}
		return true, nil
	case i == len(offers):
		return true, nil
	}
	c.say(ui.Styles.Dim.Render, goingOnLine)
	return false, nil
}

// offers are the fixes the installer can make for this answer.
func (c *folderCheck) offers(a deploy.Answers, ans probe.Answer) []offer {
	f := ans.Facts
	system := systemRefusal(a, ans) != ""
	switch f.Fix {
	case "chmod":
		return c.permissionOffers(a, ans, system)
	case "selinux_label":
		if system {
			return nil
		}
		return []offer{{fmt.Sprintf(relabelOffer, a.MusicDir), func(a *deploy.Answers) error {
			a.MusicRelabel = true
			return nil
		}}}
	case "puid_root":
		return []offer{runAsOffer(runAsRoot, 0, 0)}
	case "share_owner":
		if f.OwnerUID != nil && f.OwnerGID != nil {
			return []offer{runAsOffer(fmt.Sprintf(shareOffer, *f.OwnerUID, *f.OwnerGID), *f.OwnerUID, *f.OwnerGID)}
		}
	case "music_dir", "volume", "real_folder":
		return []offer{{anotherDir, c.newFolder}}
	}
	return nil
}

// desktopFS is the probe's fs for Docker Desktop's file sharing, where every
// file shows as owned by whoever looks.
const desktopFS = "desktop_fuse"

// permissionOffers: run chmod when the installing user may (root, or the
// folder's owner) and the folder is the music folder or in it; and run as the
// folder's owner when that is someone else than the run user, and not root.
// On a system folder (a home itself, /, a top-level folder) chmod would make
// everything in it readable by every user, keys and mail too: the installer
// never runs it there, and offers another folder instead. On a Mac, Docker
// Desktop opens files as the person running it, whoever Songstress runs as,
// and the owner the probe sees is Docker Desktop's own view: running as that
// owner changes nothing, and is never offered. Nor wherever the answer's fs
// is Docker Desktop's file sharing (desktopFS), whose words name no owner.
func (c *folderCheck) permissionOffers(a deploy.Answers, ans probe.Answer, system bool) []offer {
	var offers []offer
	dir := ans.Facts.HostFolder
	if !system && dir != "" && within(dir, a.MusicDir) && c.mayChmod(dir) {
		offers = append(offers, c.chmodOffer(dir))
	}
	uid, gid := ans.Facts.OwnerUID, ans.Facts.OwnerGID
	if !c.mac && ans.Facts.FS != desktopFS && uid != nil && gid != nil && *uid != 0 && *uid != ans.User.UID {
		offers = append(offers, runAsOffer(fmt.Sprintf(ownerOffer, *uid, *gid), *uid, *gid))
	}
	if system {
		offers = append(offers, offer{anotherDir, c.newFolder})
	}
	return offers
}

// chmodOffer runs chmod -R a+rX on dir.
func (c *folderCheck) chmodOffer(dir string) offer {
	return offer{fmt.Sprintf(chmodOffer, dir), func(*deploy.Answers) error {
		if out, err := c.run("chmod", "-R", "a+rX", dir); err != nil {
			return fmt.Errorf(chmodFailed, firstLine(out, err))
		}
		return nil
	}}
}

func (c *folderCheck) mayChmod(dir string) bool {
	if c.euid == 0 {
		return true
	}
	uid, ok := c.owner(dir)
	return ok && uid == c.euid
}

func (c *folderCheck) newFolder(a *deploy.Answers) error {
	dir, err := c.ask.folder(a.MusicDir)
	if err != nil {
		return err
	}
	a.MusicDir, a.MusicRelabel = dir, false
	return nil
}

func runAsOffer(label string, uid, gid int) offer {
	return offer{label, func(a *deploy.Answers) error {
		a.PUID, a.PGID, a.RunAs = uid, gid, true
		return nil
	}}
}

// fileOwnerUID is the owner of path on this machine.
func fileOwnerUID(path string) (int, bool) {
	st, err := os.Stat(path)
	if err != nil {
		return 0, false
	}
	s, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return int(s.Uid), true
}

// within: dir is root or a folder in it.
func within(dir, root string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(dir))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// systemDirs are the top-level folders :z must never relabel: relabelling
// one stops the system itself reading it.
var systemDirs = map[string]bool{"bin": true, "boot": true, "dev": true, "etc": true, "home": true, "lib": true,
	"lib64": true, "media": true, "mnt": true, "opt": true, "proc": true, "root": true, "run": true, "sbin": true,
	"srv": true, "sys": true, "tmp": true, "usr": true, "var": true, "Users": true, "Volumes": true}

// systemFolder: / itself, a top-level system folder itself, or a home folder
// itself. A music folder inside any of them is not one.
func systemFolder(dir string) bool {
	dir = filepath.Clean(dir)
	if home, err := os.UserHomeDir(); err == nil && dir == filepath.Clean(home) {
		return true
	}
	parts := strings.Split(strings.Trim(dir, "/"), "/")
	switch {
	case dir == "/":
		return true
	case len(parts) == 1:
		return systemDirs[parts[0]]
	case len(parts) == 2:
		return parts[0] == "home" || parts[0] == "Users"
	}
	return false
}

// firstLine is a command's first line of output, else its error.
func firstLine(out string, err error) string {
	if line, _, _ := strings.Cut(strings.TrimSpace(out), "\n"); line != "" {
		return line
	}
	return err.Error()
}

// checkFolder makes sure the image is here, then checks a's music folder with
// it, before a file is written: what the person chooses (another folder, the
// run user, :z) is what gets written.
func (r *installRun) checkFolder(a *deploy.Answers) error {
	var show execute.Shower
	if ui.Terminal() {
		show = execute.ShowOnTerminal
	}
	present, err := execute.EnsureImage(r.image, r.run, show, r.note, r.image != r.pinned)
	if err != nil || !present {
		return err
	}
	c := &folderCheck{out: r.out, run: r.run, image: r.image, euid: os.Geteuid(), owner: fileOwnerUID,
		mac: runtime.GOOS == "darwin"}
	if r.prompt {
		c.ask = wizardAsker{}
	}
	return c.settle(a)
}

// keepRelabel keeps :z for the folder it was chosen for.
func keepRelabel(a *deploy.Answers, prev deploy.Existing) {
	p := prev.Lock.Answers
	a.MusicRelabel = prev.HasLock && p.MusicRelabel && p.MusicDir == a.MusicDir
}
