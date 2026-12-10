package deploy

import (
	"fmt"
	"strings"
)

// DefaultMemLimit is Songstress's own memory ceiling (mem_limit's default in
// its compose.yaml and in the one this installer writes).
const DefaultMemLimit = "4g"

const (
	mebibyte = int64(1) << 20
	gibibyte = int64(1) << 30
	// ceilingStep rounds a ceiling down to a size people read at a glance.
	ceilingStep = 256 * mebibyte
	// smallMemory: below it a large first import may not finish.
	smallMemory = 2 * gibibyte
)

// MemCeiling is the memory ceiling for a Docker with total bytes: the smaller
// of DefaultMemLimit and about three quarters of total (rounded down to 256
// MiB, never under 256 MiB), so the container's ceiling binds before the
// machine runs out. On a machine with less than the ceiling, the kernel
// otherwise stops whatever is largest on the whole machine, and nothing says
// why. It is written as a whole number and m or g: the form Docker's
// mem_limit reads, and the one the container's own scripts read a size in.
// total 0 (Docker didn't say) keeps the default.
func MemCeiling(total int64) string {
	if total <= 0 {
		return DefaultMemLimit
	}
	ceiling := min(4*gibibyte, total/4*3/ceilingStep*ceilingStep)
	ceiling = max(ceiling, ceilingStep)
	if ceiling%gibibyte == 0 {
		return fmt.Sprintf("%dg", ceiling/gibibyte)
	}
	return fmt.Sprintf("%dm", ceiling/mebibyte)
}

// SmallMemory reports a Docker with less memory than a large first import
// may need (false when the size is unknown).
func SmallMemory(total int64) bool { return total > 0 && total < smallMemory }

// GB is n bytes in the server's own words for a size: "4.0 GB".
func GB(n int64) string { return fmt.Sprintf("%.1f GB", float64(n)/float64(gibibyte)) }

// OwnMemLimit is the SONGSTRESS_MEM_LIMIT the person set themselves, "" when
// .env has none or the installer's own. The lock records the ceiling the
// installer wrote (Answers.MemLimit), so one that differs from it was edited
// by hand; one a re-run already kept as theirs (MemLimitOwn) stays theirs; and
// an install whose lock names none had it added by hand.
func (e Existing) OwnMemLimit() string {
	v := strings.TrimSpace(e.Env["SONGSTRESS_MEM_LIMIT"])
	l := e.Lock.Answers
	if v == "" || (e.HasLock && v == l.MemLimit && !l.MemLimitOwn) {
		return ""
	}
	return v
}

// MemLimitFor is the ceiling this run writes: the person's own when they set
// one (own), else the one that fits the memory Docker has.
func MemLimitFor(prev Existing, total int64) (value string, own bool) {
	if v := prev.OwnMemLimit(); v != "" {
		return v, true
	}
	return MemCeiling(total), false
}
