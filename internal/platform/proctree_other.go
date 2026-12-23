//go:build !windows

package platform

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

type procTree struct{ pgid int }

// treePrepare puts the child in its own process group.
func treePrepare(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func treeAttach(c *exec.Cmd) (*procTree, error) { return &procTree{pgid: c.Process.Pid}, nil }

// kill sends SIGKILL to the whole group and to the descendants that left it,
// found by their parents. One whose parents are all gone and is in a group of
// its own cannot be found.
func (t *procTree) kill() error {
	// Stopped first: a stopped process neither forks nor leaves its children to
	// init, so the walk misses none.
	if syscall.Kill(-t.pgid, syscall.SIGSTOP) == syscall.ESRCH {
		return nil
	}
	seen := map[int]bool{t.pgid: true}
	var found []int
	for {
		more := descendants(t.pgid, listProcs(), seen)
		if len(more) == 0 {
			break
		}
		for _, pid := range more {
			_ = syscall.Kill(pid, syscall.SIGSTOP)
		}
		found = append(found, more...)
	}
	for _, pid := range found {
		_ = syscall.Kill(-pid, syscall.SIGKILL) // the group it leads, if it does
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
	if err := syscall.Kill(-t.pgid, syscall.SIGKILL); err != nil && err != syscall.ESRCH {
		return err
	}
	return nil
}

func (t *procTree) close() {}

type procInfo struct{ pid, ppid, pgid int }

// descendants returns the processes of the tree of root not yet in seen, and
// adds them to it.
func descendants(root int, procs []procInfo, seen map[int]bool) []int {
	var out []int
	for grew := true; grew; {
		grew = false
		for _, p := range procs {
			if p.pid > 1 && p.pid != os.Getpid() && !seen[p.pid] && (p.pgid == root || seen[p.ppid]) {
				seen[p.pid], grew = true, true
				out = append(out, p.pid)
			}
		}
	}
	return out
}

// listProcs reads /proc, or asks ps where there is none (macOS).
func listProcs() []procInfo {
	var out []procInfo
	add := func(pid, ppid, pgid string) {
		a, errA := strconv.Atoi(pid)
		b, errB := strconv.Atoi(ppid)
		c, errC := strconv.Atoi(pgid)
		if errA == nil && errB == nil && errC == nil {
			out = append(out, procInfo{a, b, c})
		}
	}
	entries, _ := os.ReadDir("/proc")
	for _, e := range entries {
		b, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		// "pid (name) state ppid pgrp ...": the name may hold spaces and parens
		f := strings.Fields(string(b)[strings.LastIndexByte(string(b), ')')+1:])
		if len(f) >= 3 {
			add(e.Name(), f[1], f[2])
		}
	}
	if len(out) > 0 {
		return out
	}
	b, _ := exec.Command("ps", "-A", "-o", "pid=", "-o", "ppid=", "-o", "pgid=").Output()
	for _, line := range strings.Split(string(b), "\n") {
		if f := strings.Fields(line); len(f) == 3 {
			add(f[0], f[1], f[2])
		}
	}
	return out
}
