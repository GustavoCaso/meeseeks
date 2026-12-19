package program

import (
	"bytes"
	"errors"
	"os"
)

// currentBootID returns a random ID the kernel generates at every boot. It
// tells processes of this boot from processes of an earlier one, because
// processStartTime restarts from zero at each boot.
func currentBootID() (string, error) {
	return readBootID("/proc/sys/kernel/random/boot_id")
}

func readBootID(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}

	id := string(bytes.TrimSpace(data))
	if id == "" {
		return "", errors.New("empty boot ID")
	}
	return id, nil
}
