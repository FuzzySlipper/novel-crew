//go:build unix

package service

import (
	"errors"
	"syscall"
)

// processAlive says whether a process on this host is running.
func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
