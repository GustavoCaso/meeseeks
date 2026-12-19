//go:build !linux

package program

// currentBootID returns no ID, because no start time recorded on these systems is
// counted from boot.
func currentBootID() (string, error) {
	return "", nil
}
