package preflight

import "testing"

const memoryCmd = "docker info --format {{.MemTotal}}"

// The memory Docker has is the truth for the container: on Docker Desktop it
// is the VM's, not the Mac's or the PC's. An answer that isn't a size is no
// answer.
func TestDockerMemory(t *testing.T) {
	cases := map[string]struct {
		run  Runner
		want int64
	}{
		"Docker Desktop's VM":  {fake(map[string]string{memoryCmd: "8217473024"}, nil), 8217473024},
		"a small board":        {fake(map[string]string{memoryCmd: " 1992294400\n"}, nil), 1992294400},
		"Docker not answering": {fake(nil, map[string]string{memoryCmd: "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?"}), 0},
		"not a size":           {fake(map[string]string{memoryCmd: "<no value>"}, nil), 0},
		"nothing":              {fake(map[string]string{memoryCmd: "0"}, nil), 0},
		"less than nothing":    {fake(map[string]string{memoryCmd: "-1"}, nil), 0},
	}
	for name, c := range cases {
		if got := DockerMemory(c.run); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}
