//go:build !darwin && !linux && !windows

package login

import (
	"errors"
	"runtime"
	"strings"
	"testing"
)

func TestUnsupportedService_MethodsReturnUnsupportedPlatform(t *testing.T) {
	service := GetService(nil)
	ctx := t.Context()

	tests := map[string]func() error{
		"Create": func() error {
			_, err := service.Create(ctx, ServiceConfig{})
			return err
		},
		"Enable": func() error {
			return service.Enable(ctx, "")
		},
		"Disable": func() error {
			return service.Disable(ctx)
		},
		"Status": func() error {
			_, err := service.Status(ctx)
			return err
		},
	}

	for name, call := range tests {
		t.Run(name, func(t *testing.T) {
			err := call()
			if !errors.Is(err, errors.ErrUnsupported) {
				t.Fatalf("%s() error = %v, want errors.ErrUnsupported", name, err)
			}
			want := "unsupported platform " + runtime.GOOS
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s() error = %q, want it to contain %q", name, err, want)
			}
		})
	}
}
