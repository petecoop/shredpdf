//go:build unix

package pdf

import (
	"os/exec"
	"syscall"
)

// The Debian launcher can keep a separate soffice.bin child. Retire the
// worker's private process group, including any surviving launcher children.
func isolateOffice(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
func killOffice(cmd *exec.Cmd)    { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
