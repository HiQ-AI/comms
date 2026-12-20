//go:build !windows

package comms

import (
	"golang.org/x/sys/unix"
	"os"
	"os/exec"
	"path/filepath"
)

func tryLock(f *os.File) error { return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) }
func (a app) running(info object) bool {
	pid, _ := info["pid"].(float64)
	if pid <= 0 {
		return false
	}
	e := unix.Kill(int(pid), 0)
	return e == nil || e == unix.EPERM
}
func (a app) dws() string {
	if p, e := exec.LookPath("dws"); e == nil {
		return p
	}
	return filepath.Join(os.Getenv("HOME"), ".local/bin/dws")
}
func setup(c *exec.Cmd) {
	if c.Args[2] == "+listen-im" {
		c.Cancel = func() error { return c.Process.Signal(unix.SIGTERM) }
	}
}
