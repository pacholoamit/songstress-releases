// Package preflighttest scripts what the commands a preflight.Runner runs
// answer, so tests need no Docker.
package preflighttest

import (
	"fmt"
	"strings"
	"sync"
)

// Exit is a command's exit status, the way the real runner reports one: it
// has an ExitCode, as *exec.ExitError does.
type Exit int

func (e Exit) Error() string { return fmt.Sprintf("exit status %d", int(e)) }

// ExitCode is the status.
func (e Exit) ExitCode() int { return int(e) }

// Reply is one answer: the command's combined output, and its error (nil, an
// Exit, or anything else a runner can return).
type Reply struct {
	Out string
	Err error
}

// Rule answers the commands whose line (name and arguments joined by spaces)
// contains Contains, with its Replies in turn; the last one repeats.
type Rule struct {
	Contains string
	Replies  []Reply
}

// Script is a preflight.Runner made of rules: the first rule that matches a
// command answers it. A command no rule matches exits 127 ("not scripted").
// Calls records every command line run, in order.
type Script struct {
	Rules []Rule
	Calls []string

	mu   sync.Mutex
	used map[int]int
}

// Run is the Runner.
func (s *Script) Run(name string, args ...string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	line := strings.Join(append([]string{name}, args...), " ")
	s.Calls = append(s.Calls, line)
	if s.used == nil {
		s.used = map[int]int{}
	}
	for i, r := range s.Rules {
		if !strings.Contains(line, r.Contains) || len(r.Replies) == 0 {
			continue
		}
		n := min(s.used[i], len(r.Replies)-1)
		s.used[i]++
		return r.Replies[n].Out, r.Replies[n].Err
	}
	return "not scripted: " + line, Exit(127)
}

// Ran counts the commands run whose line contains part.
func (s *Script) Ran(part string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, c := range s.Calls {
		if strings.Contains(c, part) {
			n++
		}
	}
	return n
}
