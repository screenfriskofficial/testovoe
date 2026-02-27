package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"golang-interview/internal/model"
)

type WithdrawalRepo struct {
	pool *pgxpool.Pool
}

func NewWithdrawalRepo(pool *pgxpool.Pool) *WithdrawalRepo {
	return &WithdrawalRepo{pool: pool}
}

func (r *WithdrawalRepo) Create(ctx context.Context, tx pgx.Tx, w *model.Withdrawal) error {
	_, err := tx.Exec(ctx,
		`INSERT INTO withdrawals (id, user_id, amount, currency, destination, status, idempotency_key, request_hash)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		w.ID, w.UserID, w.Amount, w.Currency, w.Destination, w.Status, w.IdempotencyKey, w.RequestHash,
	)
	if err != nil {
		return fmt.Errorf("insert withdrawal: %w", err)
	}
	return nil
}

func (r *WithdrawalRepo) GetByID(ctx context.Context, id uuid.UUID) (*model.Withdrawal, error) {
	var w model.Withdrawal
	err := r.pool.QueryRow(ctx,
		`SELECT id, user_id, amount, currency, destination, status, idempotency_key, request_hash, created_at, updated_at
		 FROM withdrawals
		 WHERE id = $1`,
		id,
	).Scan(&w.ID, &w.UserID, &w.Amount, &w.Currency, &w.Destination, &w.Status, &w.IdempotencyKey, &w.RequestHash, &w.CreatedAt, &w.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("get withdrawal by id: %w", err)
	}
	return &w, nil
}

func (r *WithdrawalRepo) GetByIdempotencyKey(ctx context.Context, tx pgx.Tx, key string) (*model.Withdrawal, error) {
	var w model.Withdrawal
	err := tx.QueryRow(ctx,
		`SELECT id, user_id, amount, currency, destination, status, idempotency_key, request_hash, created_at, updated_at
		 FROM withdrawals
		 WHERE idempotency_key = $1`,
		key,
	).Scan(&w.ID, &w.UserID, &w.Amount, &w.Currency, &w.Destination, &w.Status, &w.IdempotencyKey, &w.RequestHash, &w.CreatedAt, &w.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("get withdrawal by idempotency key: %w", err)
	}
	return &w, nil
}

func (r *WithdrawalRepo) UpdateStatus(ctx context.Context, tx pgx.Tx, id uuid.UUID, status model.WithdrawalStatus) error {
	tag, err := tx.Exec(ctx,
		`UPDATE withdrawals SET status = $1, updated_at = now() WHERE id = $2`,
		status, id,
	)
	if err != nil {
		return fmt.Errorf("update withdrawal status: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("withdrawal not found: %s", id)
	}
	return nil
}
