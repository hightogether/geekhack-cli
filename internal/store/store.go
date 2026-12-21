// Package store keeps the archive in SQLite. Downloaded files live next to the
// database, inside the data directory.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// ErrBusy means another ghk process is using the data directory.
var ErrBusy = errors.New("another ghk process is using this data directory")

// Store is an open archive.
type Store struct {
	Dir  string
	db   *sql.DB
	lock *sql.DB
}

// Open opens, and creates if needed, the archive in dir. Only one process may
// hold it at a time, which also keeps the request rate within its limit.
func Open(ctx context.Context, dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{Dir: dir}
	var err error
	if s.lock, err = openDB(filepath.Join(dir, "lock.db"), "busy_timeout(0)"); err != nil {
		return nil, err
	}
	// The lock lasts as long as the connection, so it cannot be left behind.
	if _, err := s.lock.ExecContext(ctx, "BEGIN EXCLUSIVE"); err != nil {
		s.Close()
		var se *sqlite.Error
		if errors.As(err, &se) && se.Code()&0xff == sqlite3.SQLITE_BUSY {
			return nil, ErrBusy
		}
		return nil, err
	}
	if s.db, err = openArchive(dir); err != nil {
		s.Close()
		return nil, err
	}
	if err := s.migrate(ctx); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// ErrNoArchive means a folder holds no archive.
var ErrNoArchive = errors.New("there is no archive")

// OpenExisting opens an archive for reading. It does not take the process lock,
// so it works while another ghk is downloading, and it creates nothing.
func OpenExisting(ctx context.Context, dir string) (*Store, error) {
	if _, err := os.Stat(filepath.Join(dir, "ghk.db")); errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w in %s; use --data-dir or run ghk archive first", ErrNoArchive, dir)
	} else if err != nil {
		return nil, err
	}
	s := &Store{Dir: dir}
	var err error
	if s.db, err = openArchive(dir); err != nil {
		return nil, err
	}
	version, err := s.version(ctx)
	if err != nil {
		s.Close()
		return nil, err
	}
	if version != len(migrations) {
		// Upgrading writes to the database, which needs the lock.
		s.Close()
		return Open(ctx, dir)
	}
	return s, nil
}

func openArchive(dir string) (*sql.DB, error) {
	return openDB(filepath.Join(dir, "ghk.db"), "busy_timeout(5000)", "foreign_keys(1)", "journal_mode(WAL)")
}

func openDB(path string, pragmas ...string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	p := filepath.ToSlash(abs)
	if p[0] != '/' {
		p = "/" + p // Windows drive letter
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: url.Values{"_pragma": pragmas}.Encode()}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// Close releases the database and the lock.
func (s *Store) Close() error {
	var errs []error
	for _, db := range []*sql.DB{s.db, s.lock} {
		if db != nil {
			errs = append(errs, db.Close())
		}
	}
	return errors.Join(errs...)
}

func (s *Store) version(ctx context.Context) (int, error) {
	var version int
	err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version)
	return version, err
}

func (s *Store) migrate(ctx context.Context) error {
	version, err := s.version(ctx)
	if err != nil {
		return err
	}
	if version > len(migrations) {
		return fmt.Errorf("the database in %s was created by a newer ghk", s.Dir)
	}
	for ; version < len(migrations); version++ {
		err := s.tx(ctx, func(tx *sql.Tx) error {
			if err := migrations[version](ctx, tx); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", version+1))
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no effect after Commit
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

const timeLayout = time.RFC3339

func now() string { return time.Now().UTC().Format(timeLayout) }
