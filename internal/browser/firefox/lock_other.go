//go:build !unix

package firefox

// profileLocked always returns false; a running Firefox is detected by the
// lock it holds on places.sqlite instead.
func profileLocked(string) bool { return false }
