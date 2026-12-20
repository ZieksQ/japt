//go:build windows

package sound

import "os"

// Windows has no SIGSTOP: pause is a no-op for the generic engine.
func stopProc(*os.Process) {}
func contProc(*os.Process) {}
