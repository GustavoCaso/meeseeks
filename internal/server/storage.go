package server

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/GustavoCaso/meeseeks/internal/config"
	"github.com/GustavoCaso/meeseeks/pkg/storage"
	"github.com/GustavoCaso/meeseeks/pkg/storage/memory"
	"github.com/GustavoCaso/meeseeks/pkg/storage/sqlite"
)

// databaseName is the run record database's file name. It sits next to the
// socket, so the instance lock covers it too.
const databaseName = "meeseeks.db"

// databaseOpenTimeout bounds opening the database, which also deletes records past
// the limits. Records it has no time to delete are left for later. It stays below
// the minute that a detached start waits for the daemon.
const databaseOpenTimeout = 30 * time.Second

// openStorage returns the configured storage and how to close it. Losing the
// run records must not stop programs, so a database that cannot be opened is
// replaced by memory until the daemon restarts. Callers must hold the instance
// lock.
func (s *Server) openStorage(ctx context.Context) (storage.Storage, func() error) {
	keepOpen := func() error { return nil }
	limits := storage.Limits{
		MaxAge:               s.storage.MaxAge,
		MaxRecordsPerProgram: s.storage.MaxRecordsPerProgram,
	}
	if s.storage.Type == config.StorageMemory {
		return memory.New(limits), keepOpen
	}

	path := filepath.Join(filepath.Dir(s.sockPath), databaseName)
	openCtx, cancel := context.WithTimeout(ctx, databaseOpenTimeout)
	defer cancel()
	db, err := sqlite.Open(openCtx, path, limits)
	if err == nil {
		return db, db.Close
	}

	fix := "leave the file in place, close any program that has it open, check that " +
		"meeseeks may read and write it, then run `meeseeks exit` and start meeseeks again"
	if errors.Is(err, sqlite.ErrUnusable) {
		fix = "run `meeseeks exit`, move the file aside, then start meeseeks again"
	}
	s.logger.Error(
		"could not open the run record database, keeping run records in memory until meeseeks restarts",
		"file",
		path,
		"error",
		err.Error(),
		"fix",
		fix,
	)
	// The configured limits are meant for a file, so memory gets its own defaults.
	fallback, _ := config.StorageConfig{Type: config.StorageMemory}.Settings()
	return memory.New(storage.Limits{
		MaxAge:               fallback.MaxAge,
		MaxRecordsPerProgram: fallback.MaxRecordsPerProgram,
	}), keepOpen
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
