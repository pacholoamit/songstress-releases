package execute

import (
	"fmt"

	"github.com/pacholoamit/songstress-releases/cli/internal/preflight"
)

// EnsureImage makes sure image is on this machine before anything runs from
// it (the folder check does, before the first start), pulling it when it
// isn't, with Docker's progress on the terminal when show is set.
//
// A pinned image that won't pull stops the install with the registry's own
// words. local is an override (--songstress-image when testing) that no
// registry may have: when it isn't here either, present is false and nothing
// runs from it before `up`, which then says what is wrong.
func EnsureImage(image string, run preflight.Runner, show Shower, report func(string), local bool) (present bool, err error) {
	if _, err := run("docker", "image", "inspect", "--format", "{{.Id}}", image); err == nil {
		return true, nil
	}
	if report != nil {
		report("Pulling Songstress (a first install downloads a few GB)…")
	}
	if show != nil {
		err = show("docker", "pull", image)
		if err != nil {
			err = fmt.Errorf("docker pull %s failed (Docker's output is above): %w", image, err)
		}
	} else if out, e := run("docker", "pull", image); e != nil {
		err = fmt.Errorf("docker pull %s failed: %w\n%s", image, e, out)
	}
	switch {
	case err == nil:
		return true, nil
	case local:
		return false, nil
	}
	return false, err
}
