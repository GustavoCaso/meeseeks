//go:build !windows && !linux && !darwin

package program

import "errors"

// sample is unsupported here, so programs report no resource usage.
func (g *platformGroup) sample() ([]processSample, error) {
	return nil, errors.ErrUnsupported
}
