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

// WithStorage sets where run records are kept. The default keeps in memory only
// what statistics need: each program's totals and last record. The caller closes
// the storage after Shutdown has returned, when every call to it has returned.
func WithStorage(s storage.Storage) Option {
	return func(m *meeseek) {
		m.storage = s
	}
}
