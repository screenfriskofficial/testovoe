package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"golang-interview/internal/model"
)

type BalanceRepo struct{}

func NewBalanceRepo() *BalanceRepo {
	return &BalanceRepo{}
}

// GetForUpdate acquires a row-level lock on the balance row within the current transaction.
// This prevents concurrent modifications (double-spend protection).
func (r *BalanceRepo) GetForUpdate(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (*model.Balance, error) {
	var b model.Balance
	err := tx.QueryRow(ctx,
		`SELECT user_id, amount, currency, updated_at
		 FROM balances
		 WHERE user_id = $1
		 FOR UPDATE`,
		userID,
	).Scan(&b.UserID, &b.Amount, &b.Currency, &b.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("get balance for update: %w", err)
	}
	return &b, nil
}

// Deduct subtracts the given amount from the user's balance within the transaction.
// The CHECK constraint on the column guarantees the balance never goes negative.
func (r *BalanceRepo) Deduct(ctx context.Context, tx pgx.Tx, userID uuid.UUID, amount decimal.Decimal) (decimal.Decimal, error) {
	var newAmount decimal.Decimal
	err := tx.QueryRow(ctx,
		`UPDATE balances
		 SET amount = amount - $1, updated_at = now()
		 WHERE user_id = $2
		 RETURNING amount`,
		amount, userID,
	).Scan(&newAmount)
	if err != nil {
		return decimal.Zero, fmt.Errorf("deduct balance: %w", err)
	}
	return newAmount, nil
}

// Credit adds the given amount back to the user's balance (for failed/reversed withdrawals).
func (r *BalanceRepo) Credit(ctx context.Context, tx pgx.Tx, userID uuid.UUID, amount decimal.Decimal) (decimal.Decimal, error) {
	var newAmount decimal.Decimal
	err := tx.QueryRow(ctx,
		`UPDATE balances
		 SET amount = amount + $1, updated_at = now()
		 WHERE user_id = $2
		 RETURNING amount`,
		amount, userID,
	).Scan(&newAmount)
	if err != nil {
		return decimal.Zero, fmt.Errorf("credit balance: %w", err)
	}
	return newAmount, nil
}
