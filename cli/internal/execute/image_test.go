package execute

import (
	"strings"
	"testing"

	"github.com/pacholoamit/songstress-releases/cli/internal/preflight/preflighttest"
)

const testImage = "ghcr.io/pacholoamit/songstress:v1"

// The image is on this machine before anything runs from it: pulled when it
// isn't, with Docker's progress on a terminal, and not again when it is.
func TestEnsureImagePullsOnlyWhatIsMissing(t *testing.T) {
	s := &preflighttest.Script{Rules: []preflighttest.Rule{{Contains: "image inspect", Replies: []preflighttest.Reply{{Out: "sha256:1"}}}}}
	if present, err := EnsureImage(testImage, s.Run, nil, nil, false); err != nil || !present || s.Ran("pull") != 0 {
		t.Errorf("present image: %v %v %q", present, err, s.Calls)
	}
	s = &preflighttest.Script{Rules: []preflighttest.Rule{
		{Contains: "image inspect", Replies: []preflighttest.Reply{{Out: "Error: No such image", Err: preflighttest.Exit(1)}}},
	}}
	var shown []string
	show := func(name string, args ...string) error {
		shown = append(shown, name+" "+strings.Join(args, " "))
		return nil
	}
	var said []string
	present, err := EnsureImage(testImage, s.Run, show, func(l string) { said = append(said, l) }, false)
	if err != nil || !present || len(shown) != 1 || shown[0] != "docker pull "+testImage {
		t.Errorf("missing image: %v %v shown %q", present, err, shown)
	}
	if len(said) != 1 || !strings.Contains(said[0], "Pulling Songstress") {
		t.Errorf("said %q", said)
	}
}

// A pinned image that won't pull stops the install with Docker's words. An
// override that isn't here and no registry has is left to `up`, and nothing
// runs from it before.
func TestEnsureImageFailures(t *testing.T) {
	s := &preflighttest.Script{Rules: []preflighttest.Rule{
		{Contains: "image inspect", Replies: []preflighttest.Reply{{Err: preflighttest.Exit(1)}}},
		{Contains: "pull", Replies: []preflighttest.Reply{{Out: "manifest unknown", Err: preflighttest.Exit(1)}}},
	}}
	if _, err := EnsureImage(testImage, s.Run, nil, nil, false); err == nil || !strings.Contains(err.Error(), "manifest unknown") ||
		!strings.Contains(err.Error(), "docker pull "+testImage) {
		t.Errorf("a pin that won't pull: %v", err)
	}
	if present, err := EnsureImage("songstress:local", s.Run, nil, nil, true); err != nil || present {
		t.Errorf("a local override: %v %v", present, err)
	}
}
