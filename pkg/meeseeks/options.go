package meeseeks

import (
	"github.com/GustavoCaso/meeseeks/pkg/logger"
	"github.com/GustavoCaso/meeseeks/pkg/storage"
)

// Option defines a function type for configuring meeseeks instances.
type Option func(*meeseek)

// Logger sets the logger instance for the meeseeks manager.
// The logger will be used for all internal logging operations.
func Logger(logger logger.Logger) Option {
	return func(m *meeseek) {
		m.logger = logger
	}
}

// WithStorage sets where run records are kept. By default no record is
// kept, and statistics cover only the runs since this Meeseek was created. The
// caller closes the storage after Shutdown has returned, when every call to it
// has returned.
func WithStorage(s storage.Storage) Option {
	return func(m *meeseek) {
		if s != nil {
			m.storage = s
		}
	}
}
