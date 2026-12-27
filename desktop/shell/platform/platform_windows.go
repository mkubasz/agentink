package platform

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type win struct{}

// Current is the Platform of the running OS.
func Current() Platform { return win{} }

// PrepareChild starts the hub in its own process group so a console break reaches only it.
// Windows has no SIGTERM: the graceful stop is CTRL_BREAK_EVENT, and the kill-on-close job
// (ChildStarted) guarantees the hub dies with the shell.
func (win) PrepareChild(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
	cmd.Cancel = func() error {
		if err := windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(cmd.Process.Pid)); err != nil { //nolint:gosec // a process id fits in uint32
			return cmd.Process.Kill()
		}

		return nil
	}
}

// ChildStarted assigns the hub to a job object that kills it when the shell's handle closes.
func (win) ChildStarted(cmd *exec.Cmd) error {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}

	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE

	//nolint:gosec // the Win32 API takes a pointer to the info struct and its size
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		_ = windows.CloseHandle(job)

		return err
	}

	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid)) //nolint:gosec // a process id fits in uint32
	if err != nil {
		_ = windows.CloseHandle(job)

		return err
	}

	defer func() { _ = windows.CloseHandle(proc) }()

	if err := windows.AssignProcessToJobObject(job, proc); err != nil {
		_ = windows.CloseHandle(job)

		return errors.Join(errors.New("assign the hub to the kill-on-close job"), err)
	}
	// The job handle stays open for the life of the shell on purpose: closing it kills the hub.
	return nil
}

// DataDir is %LOCALAPPDATA%\appID.
func (win) DataDir(appID string) (string, error) {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}

		base = filepath.Join(user, "AppData", "Local")
	}

	return filepath.Join(base, appID), nil
}

func (win) QuitSignals() []os.Signal { return []os.Signal{os.Interrupt} }

func (win) ExeSuffix() string { return ".exe" }
