package repository

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"golang-interview/internal/model"
)

type LedgerRepo struct{}

func NewLedgerRepo() *LedgerRepo {
	return &LedgerRepo{}
}

func (r *LedgerRepo) CreateEntry(ctx context.Context, tx pgx.Tx, entry *model.LedgerEntry) error {
	_, err := tx.Exec(ctx,
		`INSERT INTO ledger_entries (id, user_id, withdrawal_id, type, amount, balance_after, description)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		entry.ID, entry.UserID, entry.WithdrawalID, entry.Type, entry.Amount, entry.BalanceAfter, entry.Description,
	)
	if err != nil {
		return fmt.Errorf("insert ledger entry: %w", err)
	}
	return nil
}
