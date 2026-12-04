//go:build !unix

package bookstore

import "os"

// lock is a no-op where flock is not available; appends there rely on
// O_APPEND alone.
func lock(*os.File) error { return nil }
