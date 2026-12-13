//go:build !unix

package browser

// ProcessAlive reports whether a process with the given PID exists. It is
// not implemented on this platform and conservatively returns true.
func ProcessAlive(int) bool { return true }
