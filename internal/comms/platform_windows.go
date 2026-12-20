package comms

import (
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

func tryLock(f *os.File) error {
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
}
func (a app) running(info object) bool {
	if info["pid"] == nil {
		return false
	}
	f, e := a.lock()
	if f != nil {
		f.Close()
	}
	return e == windows.ERROR_LOCK_VIOLATION
}
func (a app) dws() string {
	b, _ := os.ReadFile(a.path("bin/dws-path.txt"))
	return strings.TrimSpace(strings.TrimPrefix(string(b), "\ufeff"))
}
func setup(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}
