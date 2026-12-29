//go:build !darwin && !linux && !windows

package login

import (
	"context"
	"errors"
	"fmt"
	"runtime"

	"github.com/GustavoCaso/meeseeks/internal/logger"
)

// unsupportedService implements Service on platforms that have no start-at-login
// integration. Every method reports that the platform is unsupported.
type unsupportedService struct{}

// getPlatformService returns a service that reports start-at-login as unsupported.
func getPlatformService(*logger.Logger) Service {
	return &unsupportedService{}
}

func unsupportedPlatformError() error {
	return fmt.Errorf("unsupported platform %s: %w", runtime.GOOS, errors.ErrUnsupported)
}

func (*unsupportedService) Create(_ context.Context, _ ServiceConfig) (Defintion, error) {
	return "", unsupportedPlatformError()
}

func (*unsupportedService) Enable(_ context.Context, _ Defintion) error {
	return unsupportedPlatformError()
}

func (*unsupportedService) Disable(_ context.Context) error {
	return unsupportedPlatformError()
}

func (*unsupportedService) Status(_ context.Context) (ServiceStatus, error) {
	return ServiceStatus{}, unsupportedPlatformError()
}
