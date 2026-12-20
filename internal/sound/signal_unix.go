//go:build !windows

package sound

import (
	"os"
	"syscall"
)

func stopProc(p *os.Process) { _ = p.Signal(syscall.SIGSTOP) }
func contProc(p *os.Process) { _ = p.Signal(syscall.SIGCONT) }
