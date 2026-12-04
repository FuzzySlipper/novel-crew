//go:build !unix

package service

// processAlive cannot tell here, so assumes the process runs.
func processAlive(int) bool { return true }
