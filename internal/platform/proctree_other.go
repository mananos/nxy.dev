//go:build !windows

package platform

import (
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

type procTree struct {
	pgid int
	mark string // environment entry of this tree alone; "" for none
}

// treePrepare puts the child in its own process group.
func treePrepare(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func treeAttach(c *exec.Cmd, mark string) (*procTree, error) {
	return &procTree{pgid: c.Process.Pid, mark: mark}, nil
}

// kill sends SIGKILL to the whole group and to the descendants that left it,
// found by their parents or by the mark in their environment. One whose parents
// are all gone, is in a group of its own and shows no mark cannot be found.
func (t *procTree) kill() error {
	// Stopped first: a stopped process neither forks nor leaves its children to
	// init, so the walk misses none.
	root := t.pgid
	if syscall.Kill(-t.pgid, syscall.SIGSTOP) == syscall.ESRCH {
		if t.mark == "" {
			return nil
		}
		root = -1 // the group is gone and its number may be someone else's by now
	}
	seen := map[int]bool{root: true}
	var found []int
	for {
		more := descendants(root, listProcs(t.mark), seen)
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
	if root == -1 {
		return nil
	}
	if err := syscall.Kill(-t.pgid, syscall.SIGKILL); err != nil && err != syscall.ESRCH {
		return err
	}
	return nil
}

func (t *procTree) close() {}

type procInfo struct {
	pid, ppid, pgid int
	marked          bool // carries the mark of the tree
}

// descendants returns the processes of the tree of root not yet in seen, and
// adds them to it.
func descendants(root int, procs []procInfo, seen map[int]bool) []int {
	var out []int
	for grew := true; grew; {
		grew = false
		for _, p := range procs {
			if p.pid > 1 && p.pid != os.Getpid() && !seen[p.pid] && (p.marked || p.pgid == root || seen[p.ppid]) {
				seen[p.pid], grew = true, true
				out = append(out, p.pid)
			}
		}
	}
	return out
}

// listProcs reads /proc, or asks ps where there is none (macOS). Only /proc
// tells which processes carry mark.
func listProcs(mark string) []procInfo {
	var out []procInfo
	add := func(pid, ppid, pgid string, marked bool) {
		a, errA := strconv.Atoi(pid)
		b, errB := strconv.Atoi(ppid)
		c, errC := strconv.Atoi(pgid)
		if errA == nil && errB == nil && errC == nil {
			out = append(out, procInfo{a, b, c, marked})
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
			marked := false
			if mark != "" {
				// NUL-separated entries; an unreadable one counts as unmarked
				env, _ := os.ReadFile("/proc/" + e.Name() + "/environ")
				marked = slices.Contains(strings.Split(string(env), "\x00"), mark)
			}
			add(e.Name(), f[1], f[2], marked)
		}
	}
	if len(out) > 0 {
		return out
	}
	b, _ := exec.Command("ps", "-A", "-o", "pid=", "-o", "ppid=", "-o", "pgid=").Output()
	for _, line := range strings.Split(string(b), "\n") {
		if f := strings.Fields(line); len(f) == 3 {
			add(f[0], f[1], f[2], false)
		}
	}
	return out
}
