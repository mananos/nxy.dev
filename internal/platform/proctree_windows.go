//go:build windows

package platform

import (
	"fmt"
	"os/exec"
	"syscall"
	"unsafe"
)

// Windows has no process groups: the child starts suspended, joins a job object
// with KILL_ON_JOB_CLOSE and only then resumes, so every descendant is born in the
// job. TerminateJobObject, or nxy dying (which closes the handle), kills them all.
var (
	ptKernel32                   = syscall.NewLazyDLL("kernel32.dll")
	ptNtdll                      = syscall.NewLazyDLL("ntdll.dll")
	procCreateJobObjectW         = ptKernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject  = ptKernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJobObject = ptKernel32.NewProc("AssignProcessToJobObject")
	procTerminateJobObject       = ptKernel32.NewProc("TerminateJobObject")
	procNtResumeProcess          = ptNtdll.NewProc("NtResumeProcess")
)

const (
	createSuspended        = 0x00000004
	createNewProcessGroup  = 0x00000200
	jobExtendedLimitInfo   = 9
	jobLimitKillOnJobClose = 0x00002000
	processTerminate       = 0x0001
	processSetQuota        = 0x0100
	processSuspendResume   = 0x0800
)

type basicLimitInformation struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type extendedLimitInformation struct {
	Basic                 basicLimitInformation
	IoInfo                [6]uint64
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

type procTree struct{ job uintptr }

func treePrepare(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createSuspended | createNewProcessGroup}
}

// treeAttach puts the suspended child in a fresh job and resumes it. On error the
// caller must kill the child: it is still suspended. The mark of the tree is not
// needed: the job already holds every descendant.
func treeAttach(c *exec.Cmd, _ string) (*procTree, error) {
	job, _, err := procCreateJobObjectW.Call(0, 0)
	if job == 0 {
		return nil, fmt.Errorf("CreateJobObject: %w", err)
	}
	t := &procTree{job: job}
	var info extendedLimitInformation
	info.Basic.LimitFlags = jobLimitKillOnJobClose
	if r, _, err := procSetInformationJobObject.Call(job, jobExtendedLimitInfo, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info)); r == 0 {
		t.close()
		return nil, fmt.Errorf("SetInformationJobObject: %w", err)
	}
	h, err := syscall.OpenProcess(processSetQuota|processTerminate|processSuspendResume, false, uint32(c.Process.Pid))
	if err != nil {
		t.close()
		return nil, fmt.Errorf("OpenProcess: %w", err)
	}
	defer syscall.CloseHandle(h)
	if r, _, err := procAssignProcessToJobObject.Call(job, uintptr(h)); r == 0 {
		t.close()
		return nil, fmt.Errorf("AssignProcessToJobObject: %w", err)
	}
	if st, _, _ := procNtResumeProcess.Call(uintptr(h)); st != 0 {
		t.close()
		return nil, fmt.Errorf("NtResumeProcess: NTSTATUS 0x%x", st)
	}
	return t, nil
}

func (t *procTree) kill() error {
	if r, _, err := procTerminateJobObject.Call(t.job, 1); r == 0 {
		return fmt.Errorf("TerminateJobObject: %w", err)
	}
	return nil
}

// close releases the job; KILL_ON_JOB_CLOSE kills whatever is still in it.
func (t *procTree) close() { syscall.CloseHandle(syscall.Handle(t.job)) }
