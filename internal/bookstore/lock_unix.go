//go:build unix

package bookstore

import (
	"os"
	"syscall"
)

// lock takes an exclusive lock on an open file, so appends from several
// processes never interleave.
func lock(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX) }
