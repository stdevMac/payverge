package testdb

import (
	"context"
	"database/sql"
	"testing"

	"gorm.io/gorm"
)

// HangUpDuringCommit makes db behave as when the client of a request goes away
// while COMMIT is under way: the database keeps the rows, hangUp cancels the
// request, and like pgx the commit then reports the cancelled context. It lasts
// until the returned function is called.
func HangUpDuringCommit(t testing.TB, db *gorm.DB, hangUp context.CancelFunc) (restore func()) {
	t.Helper()
	return replaceCommit(t, db, func(ctx context.Context) error {
		hangUp()
		return ctx.Err()
	})
}

// LoseCommitAnswer makes the next commits of db store their rows and report err,
// as when a time limit or a lost connection ends the wait for the answer. It
// lasts for that many commits, or until the returned function is called.
func LoseCommitAnswer(t testing.TB, db *gorm.DB, commits int, err error) (restore func()) {
	t.Helper()
	return replaceCommit(t, db, func(context.Context) error {
		if commits--; commits < 0 {
			return nil
		}
		return err
	})
}

func replaceCommit(t testing.TB, db *gorm.DB, answer func(context.Context) error) (restore func()) {
	t.Helper()
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql.DB: %v", err)
	}
	before := db.ConnPool
	db.ConnPool = &hangUpPool{DB: sqlDB, answer: answer}
	db.Statement.ConnPool = db.ConnPool
	return func() { db.ConnPool, db.Statement.ConnPool = before, before }
}

type hangUpPool struct {
	*sql.DB
	answer func(context.Context) error
}

func (p *hangUpPool) GetDBConn() (*sql.DB, error) { return p.DB, nil }

func (p *hangUpPool) BeginTx(ctx context.Context, opts *sql.TxOptions) (gorm.ConnPool, error) {
	// The driver sees the end of the context, not database/sql: that one would
	// roll back by itself, which is the harmless half of this race.
	tx, err := p.DB.BeginTx(context.WithoutCancel(ctx), opts)
	if err != nil {
		return nil, err
	}
	return &hangUpTx{Tx: tx, ctx: ctx, answer: p.answer}, nil
}

type hangUpTx struct {
	*sql.Tx
	ctx    context.Context
	answer func(context.Context) error
}

func (tx *hangUpTx) Commit() error {
	if err := tx.Tx.Commit(); err != nil {
		return err
	}
	return tx.answer(tx.ctx)
}
