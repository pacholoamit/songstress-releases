package cmd

import "github.com/pacholoamit/songstress-releases/cli/internal/deploy"

// memoryWarning is said before anything starts when Docker has less than 2 GB
// ("" otherwise, and when Docker didn't say). The install goes on: the
// ceiling still fits what Docker has.
func memoryWarning(total int64) string {
	if !deploy.SmallMemory(total) {
		return ""
	}
	return "Docker has only " + deploy.GB(total) + " of memory, so a large first import may not finish. " +
		"Give Docker more if you can (on Docker Desktop: Settings ▸ Resources); the install goes on"
}

// memoryLines are the summary's word on the memory ceiling: how much, whose,
// and how to change it (none when the install writes none).
func memoryLines(a deploy.Answers, total int64, env, again string) []string {
	var lines []string
	switch {
	case a.MemLimit == "":
	case a.MemLimitOwn:
		lines = append(lines, "  memory: Songstress may use up to "+a.MemLimit+", your own SONGSTRESS_MEM_LIMIT in "+env+
			" (a re-run keeps it)")
	default:
		has := "Docker didn't say how much memory it has"
		if total > 0 {
			has = "Docker has " + deploy.GB(total)
		}
		lines = append(lines,
			"  memory: Songstress may use up to "+a.MemLimit+" ("+has+") — SONGSTRESS_MEM_LIMIT in "+env,
			"            to change it, edit it there and re-run `"+again+" --yes`: a re-run keeps your own")
	}
	return append(lines, tmpLines(a, env)...)
}

// tmpLines say /tmp's size, only when it isn't the usual 1536m.
func tmpLines(a deploy.Answers, env string) []string {
	switch {
	case a.TmpSize == "" || a.TmpSize == deploy.DefaultTmpSize:
		return nil
	case a.TmpSizeOwn:
		return []string{"  /tmp: up to " + a.TmpSize + ", your own SONGSTRESS_TMP_SIZE in " + env + " (a re-run keeps it)"}
	}
	return []string{"  /tmp: up to " + a.TmpSize + " of that ceiling, in memory — SONGSTRESS_TMP_SIZE in " + env}
}
