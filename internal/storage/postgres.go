package storage

import (
	"context"
	"database/sql"
	"errors"

	"github.com/lib/pq"
)

func OpenPostgres(ctx context.Context, connection string) (*sql.DB, error) {
	connector, err := pq.NewConnector(connection)
	if err != nil {
		return nil, errors.New("invalid PostgreSQL connection settings")
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(10)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func InitPostgres(ctx context.Context, db *sql.DB, schema string, seed func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(12056, 1)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, schema); err != nil {
		return err
	}
	if err := seed(tx); err != nil {
		return err
	}
	return tx.Commit()
}
