// Package sqlite keeps run records in a SQLite database, so they survive a
// restart. It is a separate package so that only its users compile the driver,
// which needs no cgo.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"modernc.org/sqlite" // Registers the "sqlite" driver.
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/GustavoCaso/meeseeks/pkg/program"
	"github.com/GustavoCaso/meeseeks/pkg/storage"
)

// layoutVersion is stored in the database as its user_version. The first change
// to the layout must raise it and migrate older databases (ADR-0023).
const layoutVersion = 1

// applicationID marks a database as ours ("MEES" in ASCII). Other applications
// also number their layouts from 1, so user_version cannot tell them apart.
const applicationID = 0x4D454553

// layout creates an empty database. Times and durations are in nanoseconds.
// run_records_by_program finds a program's records in the order they were stored,
// because an index entry ends with the record's id.
const layout = `
CREATE TABLE run_records (
	id                INTEGER PRIMARY KEY,
	program           TEXT    NOT NULL,
	retry             INTEGER NOT NULL,
	started_at        INTEGER NOT NULL,
	duration          INTEGER NOT NULL,
	state             TEXT    NOT NULL,
	exit_code         INTEGER,
	interrupted       INTEGER NOT NULL,
	cpu_time          INTEGER NOT NULL,
	peak_memory_bytes INTEGER NOT NULL,
	peak_processes    INTEGER NOT NULL,
	peak_threads      INTEGER NOT NULL
);
CREATE INDEX run_records_by_program ON run_records (program);
CREATE INDEX run_records_by_start ON run_records (program, started_at);
CREATE INDEX run_records_by_end ON run_records (started_at + duration);
CREATE TABLE totals (
	program    TEXT    PRIMARY KEY,
	successful INTEGER NOT NULL,
	failed     INTEGER NOT NULL,
	retries    INTEGER NOT NULL
);`

// ErrUnavailable is wrapped by the error of Open if the database cannot be used
// for now: another program holds a lock on it, it cannot be accessed, or the
// context reached its deadline. The file itself may be healthy.
var ErrUnavailable = errors.New("database is unavailable")

const recordColumns = `program, retry, started_at, duration, state, exit_code, interrupted,
	cpu_time, peak_memory_bytes, peak_processes, peak_threads`

// Storage is a storage.Storage backed by one SQLite database file.
type Storage struct {
	db     *sql.DB
	path   string
	limits storage.Limits
}

// Open opens the database at path, creating it if it does not exist, and deletes
// the records that limits no longer allow. The directory must exist. Only one
// process may use a database at a time. Close the storage after its last use.
func Open(ctx context.Context, path string, limits storage.Limits) (*Storage, error) {
	s, err := open(ctx, path, limits)
	if err != nil && isUnavailable(ctx, err) {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return s, err
}

func open(ctx context.Context, path string, limits storage.Limits) (*Storage, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve database path: %w", err)
	}

	// SQLite would create the file readable by every user.
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err = file.Close(); err != nil {
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}

	db, err := sql.Open("sqlite", dataSource(path))
	if err != nil {
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	// SQLite allows one writer, and a second connection would only wait for it.
	db.SetMaxOpenConns(1)

	s := &Storage{db: db, path: path, limits: limits}
	if err = s.prepare(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	return s, nil
}

// isUnavailable reports whether err comes from a lock, missing access or the
// deadline of ctx, rather than from the content of the database.
func isUnavailable(ctx context.Context, err error) bool {
	if errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EROFS) ||
		errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return true
	}
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) {
		return false
	}
	switch sqliteErr.Code() & 0xff { // The low byte is the primary result code.
	case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED,
		sqlite3.SQLITE_PERM, sqlite3.SQLITE_READONLY, sqlite3.SQLITE_CANTOPEN:
		return true
	default:
		return false
	}
}

// dataSource returns path as a URI, because the driver and SQLite give "?", "#"
// and "%" in a plain path or an unescaped URI a meaning of their own. The busy
// timeout lets someone look at the database with another tool.
func dataSource(path string) string {
	slashed := filepath.ToSlash(path)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed // A Windows drive, as in file:///C:/dir/file.
	}
	uri := url.URL{Scheme: "file", Path: slashed, RawQuery: "_pragma=busy_timeout(5000)"}
	return uri.String()
}

// Close closes the database.
func (s *Storage) Close() error {
	return s.db.Close()
}

// prepare creates the layout in an empty database, rejects one it does not
// understand, and applies the limits.
func (s *Storage) prepare(ctx context.Context) error {
	return s.inTransaction(ctx, func(tx *sql.Tx) error {
		var application, version, objects int
		row := tx.QueryRowContext(ctx, "PRAGMA application_id")
		if err := row.Scan(&application); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
			return err
		}
		row = tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master")
		if err := row.Scan(&objects); err != nil {
			return err
		}

		switch {
		case application == 0 && version == 0 && objects == 0:
			create := fmt.Sprintf("%s\nPRAGMA application_id = %d;\nPRAGMA user_version = %d;",
				layout, applicationID, layoutVersion)
			if _, err := tx.ExecContext(ctx, create); err != nil {
				return fmt.Errorf("create layout: %w", err)
			}
		case application != applicationID:
			return errors.New("not a meeseeks database")
		case version > layoutVersion:
			return fmt.Errorf(
				"layout version %d was written by a newer meeseeks, this one understands up to %d",
				version, layoutVersion,
			)
		case version != layoutVersion:
			return fmt.Errorf("unknown layout version %d", version)
		}

		if err := checkPages(ctx, tx); err != nil {
			return err
		}

		if err := s.deleteExpired(ctx, tx); err != nil {
			return err
		}
		return s.deleteExcess(ctx, tx)
	})
}

// checkPages reads the whole database, because SQLite otherwise reports a damaged
// page only when a query reaches it, after the caller could have replaced the
// storage.
func checkPages(ctx context.Context, tx *sql.Tx) error {
	var result string
	if err := tx.QueryRowContext(ctx, "PRAGMA quick_check(1)").Scan(&result); err != nil {
		if isUnavailable(ctx, err) {
			return fmt.Errorf("check database: %w", err)
		}
		return fmt.Errorf("database is damaged: %w", err)
	}
	if result != "ok" {
		return fmt.Errorf("database is damaged: %s", result)
	}
	return nil
}

// Store implements storage.Storage.
func (s *Storage) Store(ctx context.Context, record storage.RunRecord) error {
	err := s.inTransaction(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			"INSERT INTO run_records ("+recordColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			record.ProgramName, record.Retry, record.StartedAt.UnixNano(), int64(record.Duration),
			program.StateToString[record.State], record.ExitCode, record.Interrupted,
			int64(record.CPUTime), int64(record.PeakMemoryBytes), //nolint:gosec // Below 8 EiB
			record.PeakProcesses, record.PeakThreads,
		)
		if err != nil {
			return err
		}

		added := storage.Totals{}.Add(record)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO totals (program, successful, failed, retries) VALUES (?, ?, ?, ?)
			ON CONFLICT (program) DO UPDATE SET
				successful = successful + excluded.successful,
				failed = failed + excluded.failed,
				retries = retries + excluded.retries`,
			record.ProgramName, added.Successful, added.Failed, added.Retries,
		)
		if err != nil {
			return err
		}

		if err = s.deleteExpired(ctx, tx); err != nil {
			return err
		}
		return s.deleteExcessOf(ctx, tx, record.ProgramName)
	})
	if err != nil {
		return fmt.Errorf("write run record to %s: %w", s.path, err)
	}
	return nil
}

// deleteExpired applies the age limit to every program, because one that no
// longer runs would otherwise keep its records forever.
func (s *Storage) deleteExpired(ctx context.Context, tx *sql.Tx) error {
	if s.limits.MaxAge <= 0 {
		return nil
	}
	oldest := time.Now().Add(-s.limits.MaxAge).UnixNano()
	_, err := tx.ExecContext(ctx, "DELETE FROM run_records WHERE started_at + duration < ?", oldest)
	if err != nil {
		return fmt.Errorf("delete expired run records: %w", err)
	}
	return nil
}

// deleteExcess applies the record limit to every program. The limit may have
// been lowered since the database was last open.
func (s *Storage) deleteExcess(ctx context.Context, tx *sql.Tx) error {
	if s.limits.MaxRecordsPerProgram <= 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `
		DELETE FROM run_records WHERE id IN (
			SELECT id FROM (
				SELECT id, row_number() OVER (
					PARTITION BY program ORDER BY id DESC
				) AS position FROM run_records
			) WHERE position > ?
		)`, s.limits.MaxRecordsPerProgram)
	if err != nil {
		return fmt.Errorf("delete excess run records: %w", err)
	}
	return nil
}

func (s *Storage) deleteExcessOf(ctx context.Context, tx *sql.Tx, programName string) error {
	if s.limits.MaxRecordsPerProgram <= 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `
		DELETE FROM run_records WHERE id IN (
			SELECT id FROM run_records WHERE program = ?
			ORDER BY id DESC LIMIT -1 OFFSET ?
		)`, programName, s.limits.MaxRecordsPerProgram)
	if err != nil {
		return fmt.Errorf("delete excess run records: %w", err)
	}
	return nil
}

// RecordsSince implements storage.Storage.
func (s *Storage) RecordsSince(
	ctx context.Context,
	programName string,
	since time.Time,
) ([]storage.RunRecord, error) {
	// The zero time is out of range for UnixNano.
	from := int64(math.MinInt64)
	if !since.IsZero() {
		from = since.UnixNano()
	}

	records, err := s.query(ctx,
		"SELECT "+recordColumns+" FROM run_records WHERE program = ? AND started_at >= ? "+
			"ORDER BY started_at, id", programName, from)
	if err != nil {
		return nil, fmt.Errorf("read run records from %s: %w", s.path, err)
	}
	return records, nil
}

// Summary implements storage.Storage.
func (s *Storage) Summary(ctx context.Context, programName string) (storage.Summary, error) {
	var summary storage.Summary

	row := s.db.QueryRowContext(ctx,
		"SELECT successful, failed, retries FROM totals WHERE program = ?", programName)
	err := row.Scan(&summary.Totals.Successful, &summary.Totals.Failed, &summary.Totals.Retries)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return storage.Summary{}, fmt.Errorf("read totals from %s: %w", s.path, err)
	}

	records, err := s.query(ctx,
		"SELECT "+recordColumns+" FROM run_records WHERE program = ? "+
			"ORDER BY id DESC LIMIT 1", programName)
	if err != nil {
		return storage.Summary{}, fmt.Errorf("read last run record from %s: %w", s.path, err)
	}
	if len(records) > 0 {
		summary.Last = &records[0]
	}
	return summary, nil
}

func (s *Storage) query(
	ctx context.Context,
	query string,
	args ...any,
) ([]storage.RunRecord, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	records := []storage.RunRecord{}
	for rows.Next() {
		var record storage.RunRecord
		var startedAt int64
		var state string
		err = rows.Scan(
			&record.ProgramName, &record.Retry, &startedAt, &record.Duration, &state,
			&record.ExitCode, &record.Interrupted, &record.CPUTime, &record.PeakMemoryBytes,
			&record.PeakProcesses, &record.PeakThreads,
		)
		if err != nil {
			return nil, err
		}
		record.StartedAt = time.Unix(0, startedAt)
		if record.State, err = parseState(state); err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, rows.Err()
}

func parseState(name string) (program.ProcessState, error) {
	for state, stateName := range program.StateToString {
		if stateName == name {
			return state, nil
		}
	}
	return program.StateNotStarted, fmt.Errorf("unknown final state %q", name)
}

func (s *Storage) inTransaction(ctx context.Context, work func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err = work(tx); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	return tx.Commit()
}
