//go:build !unix

package pdf

import "os/exec"

func isolateOffice(cmd *exec.Cmd) {}
func killOffice(cmd *exec.Cmd)    { _ = cmd.Process.Kill() }
