package server

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/GustavoCaso/meeseeks/internal/config"
	"github.com/GustavoCaso/meeseeks/pkg/meeseeks"
)

// databaseName is the run record database's file name. It sits next to the
// socket, so the instance lock covers it too.
const databaseName = "meeseeks.db"

// databaseOpenTimeout bounds opening the database, which also deletes expired
// records. It stays below the minute that a detached start waits for the daemon.
const databaseOpenTimeout = 30 * time.Second

// DatabaseStorage is a storage that must be closed after its last use.
type DatabaseStorage interface {
	meeseeks.Storage
	Close() error
}

// DatabaseOpener opens the run record database at path.
type DatabaseOpener func(
	ctx context.Context, path string, limits meeseeks.Limits,
) (DatabaseStorage, error)

// Option configures a Server.
type Option func(*Server)

// Database sets how the sqlite storage type opens its database. It is passed in
// because the desktop app imports this package for its client and must not link
// the SQLite driver.
func Database(open DatabaseOpener) Option {
	return func(s *Server) {
		s.openDatabase = open
	}
}

// openStorage returns the configured storage and how to close it. Losing the
// run records must not stop programs, so a database that cannot be opened is
// replaced by memory until the daemon restarts. Callers must hold the instance
// lock.
func (s *Server) openStorage(ctx context.Context) (meeseeks.Storage, func() error) {
	keepOpen := func() error { return nil }
	limits := meeseeks.Limits{
		MaxAge:               s.storage.MaxAge,
		MaxRecordsPerProgram: s.storage.MaxRecordsPerProgram,
	}
	if s.storage.Type == config.StorageMemory {
		return meeseeks.NewMemoryStorage(limits), keepOpen
	}

	path := filepath.Join(filepath.Dir(s.sockPath), databaseName)
	err := errors.New("this build does not include SQLite")
	if s.openDatabase != nil {
		openCtx, cancel := context.WithTimeout(ctx, databaseOpenTimeout)
		defer cancel()
		var database DatabaseStorage
		if database, err = s.openDatabase(openCtx, path, limits); err == nil {
			return database, database.Close
		}
	}

	s.logger.Error(
		"could not open the run record database, keeping run records in memory until meeseeks restarts",
		"file",
		path,
		"error",
		err.Error(),
		"fix",
		"run `meeseeks exit`, move the file aside, then start meeseeks again",
	)
	// nil lets the manager use its default. The limits are meant for a file.
	return nil, keepOpen
}

// warnIfStorageChanged reports that a reload leaves the storage as it is.
func (s *Server) warnIfStorageChanged(cfg *config.Config) {
	settings, err := cfg.Storage.Settings()
	if err != nil || settings == s.storage {
		return
	}
	s.logger.Warn(
		"the storage configuration changed, restart meeseeks to apply it",
		"fix", "run `meeseeks exit`, then start meeseeks again",
	)
}
