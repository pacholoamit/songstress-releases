package preflight

import (
	"strconv"
	"strings"
)

// DockerMemory is the memory Docker has, in bytes, as `docker info` says
// (MemTotal): on Docker Desktop that is its VM's, the truth for a container
// there, not the Mac's or the PC's. 0 when Docker doesn't say.
func DockerMemory(run Runner) int64 {
	out, err := run("docker", "info", "--format", "{{.MemTotal}}")
	if err != nil {
		return 0
	}
	n, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}
