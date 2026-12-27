package service

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// Let MiniWDL perform its own executor cleanup on cancellation. Signal its
// local process group so subprocesses also see cancellation.
func prepareRuntimeProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGTERM}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.WaitDelay = 10 * time.Second
}
