//go:build !windows

package batch

import "syscall"

// processAlive reports whether the program with process number pid is
// still running.
func processAlive(pid int) bool {
	return syscall.Kill(pid, 0) == nil || syscall.Kill(pid, 0) == syscall.EPERM
}
