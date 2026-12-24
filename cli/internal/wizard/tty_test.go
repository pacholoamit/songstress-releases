//go:build darwin || linux

package wizard

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/huh/v2"

	"github.com/pacholoamit/songstress-releases/cli/internal/deploy"
)

// tty is a pseudo-terminal the forms run in: the test reads what they draw
// and types into them.
type tty struct {
	master, slave *os.File
	mu            sync.Mutex
	drawn         bytes.Buffer
	changed       chan struct{}
}

// newTTY opens a pty as a terminal that reports no size opens (expect's
// default, some serial and web consoles): 0 columns, 0 rows. The forms run
// in it until the test ends.
func newTTY(t *testing.T) *tty {
	t.Helper()
	master, slave, err := openPTY()
	if err != nil {
		t.Skipf("no pseudo-terminal here: %v", err)
	}
	p := &tty{master: master, slave: slave, changed: make(chan struct{}, 1)}
	go p.read()
	in, out := termIn, termOut
	termIn, termOut = slave, slave
	t.Cleanup(func() {
		termIn, termOut = in, out
		slave.Close()
		master.Close()
	})
	return p
}

func (p *tty) read() {
	buf := make([]byte, 4096)
	for {
		n, err := p.master.Read(buf)
		p.mu.Lock()
		p.drawn.Write(buf[:n])
		p.mu.Unlock()
		select {
		case p.changed <- struct{}{}:
		default:
		}
		if err != nil {
			return
		}
	}
}

func (p *tty) screen() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.drawn.String()
}

// run runs form in the pty; once it has drawn want, it types keys. It
// returns the form's error.
func (p *tty) run(t *testing.T, form func() error, want, keys string) error {
	t.Helper()
	errc := make(chan error, 1)
	go func() { errc <- form() }()
	deadline := time.After(20 * time.Second)
	typed := false
	for {
		select {
		case err := <-errc:
			return err
		case <-p.changed:
			if !typed && strings.Contains(p.screen(), want) {
				typed = true
				if _, err := p.master.WriteString(keys); err != nil {
					t.Fatal(err)
				}
			}
		case <-deadline:
			t.Fatalf("the form never ended; it drew:\n%q", p.screen())
		}
	}
}

// A form that panics (here a field's own check, on Enter) ends in one plain
// sentence that says how to install with flags: no Go trace on the terminal
// or on stderr.
func TestAFormThatPanicsEndsInOneSentence(t *testing.T) {
	p := newTTY(t)
	f, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	stderr := os.Stderr
	os.Stderr = f
	t.Cleanup(func() { os.Stderr = stderr })
	v := "x"
	err = p.run(t, func() error {
		return runForm(huh.NewGroup(huh.NewInput().Title("Panics").Value(&v).Validate(func(string) error { panic("boom") })))
	}, "Panics", "\r")
	if !errors.Is(err, ErrCrashed) || !strings.Contains(err.Error(), "songstress install --yes --music-dir") {
		t.Errorf("err = %v", err)
	}
	if b, _ := os.ReadFile(f.Name()); len(b) != 0 {
		t.Errorf("stderr got:\n%s", b)
	}
	if s := p.screen(); strings.Contains(s, "goroutine") || strings.Contains(s, "boom") {
		t.Errorf("the terminal got a Go trace:\n%q", s)
	}
}

// Every form of the wizard runs in a terminal that reports 0 columns (it
// panicked there in a text input's placeholder), and is left as asked.
func TestTheFormsRunInATerminalThatReportsNoSize(t *testing.T) {
	forms := map[string]struct {
		run   func() error
		title string
	}{
		"install directory": {func() error { _, err := AskInstallDir("/srv/songstress"); return err }, "Install directory"},
		// Its tallest page is taller than 24 rows: huh then draws each page
		// one row taller than the window, and the top line, this question's
		// title, scrolls off (as on a real 24-row terminal).
		"the wizard": {func() error {
			_, _, err := Run(deploy.Answers{MusicDir: "/srv/music", Port: 8090, AdminEmail: "a@b.c"}, Options{})
			return err
		}, "Your music folder"},
		"the music folder again": {func() error { _, err := AskMusicDir("/srv/music"); return err }, "Music library path"},
		"what now":               {func() error { _, err := Choose("What now?", []string{"Check again", "Go on"}); return err }, "What now?"},
		"an empty input with a placeholder": {func() error {
			v := ""
			return runForm(huh.NewGroup(huh.NewInput().Title("SMTP host").Placeholder("smtp.example.com").Value(&v)))
		}, "SMTP host"},
	}
	for name, f := range forms {
		t.Run(name, func(t *testing.T) {
			p := newTTY(t)
			err := p.run(t, f.run, f.title, "\x03")
			if !errors.Is(err, ErrCancelled) {
				t.Errorf("err = %v, want the cancel; it drew:\n%q", err, p.screen())
			}
			if s := p.screen(); strings.Contains(s, "panic") || strings.Contains(s, "goroutine") {
				t.Errorf("it drew a Go trace:\n%s", s)
			}
		})
	}
}
