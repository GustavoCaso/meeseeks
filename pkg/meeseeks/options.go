package meeseeks

import "github.com/GustavoCaso/meeseeks/pkg/logger"

// Option defines a function type for configuring meeseeks instances.
type Option func(*meeseek)

// Logger sets the logger instance for the meeseeks manager.
// The logger will be used for all internal logging operations.
func Logger(logger logger.Logger) Option {
	return func(m *meeseek) {
		m.logger = logger
	}
}

// WithStorage sets where run records are kept. The default keeps the last 1000
// records of each program in memory. The caller closes the storage after
// Shutdown has returned. If the storage is too slow, Shutdown gives up on it
// after 5 seconds: the calls waiting are dropped, but the one in flight may
// still return afterwards.
func WithStorage(storage Storage) Option {
	return func(m *meeseek) {
		m.storage = storage
	}
}
