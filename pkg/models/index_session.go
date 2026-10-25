package models

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"time"
)

type indexSessionKey struct{}
type indexSession struct {
	db   *DB
	conn *sql.Conn
}

func (db *DB) session(ctx context.Context) *sql.Conn {
	if s, ok := ctx.Value(indexSessionKey{}).(*indexSession); ok && s.db == db {
		return s.conn
	}
	return nil
}

// LockIndex serializes a repository's structure and derived writes across
// processes. The returned context routes this DB's operations to the locked
// session, so a pool with one connection works too. Release after all workers
// have finished; a canceled request must not leave a session lock in the pool.
func (db *DB) LockIndex(ctx context.Context, repoID string) (context.Context, func(), error) {
	if db.session(ctx) != nil || db.readTx(ctx) != nil {
		return ctx, nil, fmt.Errorf("nested index session is unsupported")
	}
	conn, err := db.DB.Conn(ctx)
	if err != nil {
		return ctx, nil, err
	}
	discard := func() {
		_ = conn.Raw(func(interface{}) error { return driver.ErrBadConn })
		_ = conn.Close()
	}
	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock(hashtextextended($1, 0))", "codeatlas.index:"+repoID); err != nil {
		discard() // uncertain acquisition after cancellation cannot leak a lock
		return ctx, nil, err
	}
	release := func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var unlocked bool
		err := conn.QueryRowContext(cleanup, "SELECT pg_advisory_unlock(hashtextextended($1, 0))", "codeatlas.index:"+repoID).Scan(&unlocked)
		if err != nil || !unlocked {
			discard()
			return
		}
		_ = conn.Close()
	}
	return context.WithValue(ctx, indexSessionKey{}, &indexSession{db: db, conn: conn}), release, nil
}

func (db *DB) ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error) {
	if tx := db.readTx(ctx); tx != nil {
		return tx.ExecContext(ctx, query, args...)
	}
	if conn := db.session(ctx); conn != nil {
		return conn.ExecContext(ctx, query, args...)
	}
	return db.DB.ExecContext(ctx, query, args...)
}

func (db *DB) QueryContext(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error) {
	if tx := db.readTx(ctx); tx != nil {
		return tx.QueryContext(ctx, query, args...)
	}
	if conn := db.session(ctx); conn != nil {
		return conn.QueryContext(ctx, query, args...)
	}
	return db.DB.QueryContext(ctx, query, args...)
}

func (db *DB) QueryRowContext(ctx context.Context, query string, args ...interface{}) *sql.Row {
	if tx := db.readTx(ctx); tx != nil {
		return tx.QueryRowContext(ctx, query, args...)
	}
	if conn := db.session(ctx); conn != nil {
		return conn.QueryRowContext(ctx, query, args...)
	}
	return db.DB.QueryRowContext(ctx, query, args...)
}

func (db *DB) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	if tx := db.readTx(ctx); tx != nil {
		return tx.PrepareContext(ctx, query)
	}
	if conn := db.session(ctx); conn != nil {
		return conn.PrepareContext(ctx, query)
	}
	return db.DB.PrepareContext(ctx, query)
}

func (db *DB) BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error) {
	if db.readTx(ctx) != nil {
		return nil, fmt.Errorf("nested read transaction is unsupported")
	}
	if conn := db.session(ctx); conn != nil {
		return conn.BeginTx(ctx, opts)
	}
	return db.DB.BeginTx(ctx, opts)
}
