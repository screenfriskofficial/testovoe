package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"golang-interview/internal/model"
	"golang-interview/internal/repository"
)

var (
	ErrInsufficientBalance  = errors.New("insufficient balance")
	ErrIdempotencyConflict  = errors.New("idempotency key conflict: payload mismatch")
	ErrWithdrawalNotFound   = errors.New("withdrawal not found")
	ErrInvalidStatus        = errors.New("withdrawal status does not allow this operation")
	ErrInvalidAmount        = errors.New("amount must be greater than zero")
	ErrMissingIdempotency   = errors.New("idempotency_key is required")
	ErrMissingDestination   = errors.New("destination is required")
	ErrMissingUserID        = errors.New("user_id is required")
	ErrUnsupportedCurrency  = errors.New("unsupported currency")
)

type WithdrawalService struct {
	pool           *pgxpool.Pool
	balanceRepo    *repository.BalanceRepo
	withdrawalRepo *repository.WithdrawalRepo
	ledgerRepo     *repository.LedgerRepo
}

func NewWithdrawalService(
	pool *pgxpool.Pool,
	balanceRepo *repository.BalanceRepo,
	withdrawalRepo *repository.WithdrawalRepo,
	ledgerRepo *repository.LedgerRepo,
) *WithdrawalService {
	return &WithdrawalService{
		pool:           pool,
		balanceRepo:    balanceRepo,
		withdrawalRepo: withdrawalRepo,
		ledgerRepo:     ledgerRepo,
	}
}

func (s *WithdrawalService) CreateWithdrawal(ctx context.Context, req model.CreateWithdrawalRequest) (*model.Withdrawal, error) {
	if err := s.validateRequest(req); err != nil {
		return nil, err
	}

	requestHash := computeHash(req)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	// Check idempotency: if a withdrawal with this key already exists, handle accordingly.
	existing, err := s.withdrawalRepo.GetByIdempotencyKey(ctx, tx, req.IdempotencyKey)
	if err == nil {
		// Found existing withdrawal with this idempotency key.
		if existing.RequestHash != requestHash {
			slog.WarnContext(ctx, "idempotency conflict",
				"idempotency_key", req.IdempotencyKey,
				"existing_hash", existing.RequestHash,
				"new_hash", requestHash,
			)
			return nil, ErrIdempotencyConflict
		}
		slog.InfoContext(ctx, "idempotent request returned cached result",
			"withdrawal_id", existing.ID,
			"idempotency_key", req.IdempotencyKey,
		)
		return existing, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("check idempotency: %w", err)
	}

	// Lock the balance row to prevent double-spend.
	balance, err := s.balanceRepo.GetForUpdate(ctx, tx, req.UserID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("user not found: %s", req.UserID)
		}
		return nil, err
	}

	if balance.Amount.LessThan(req.Amount) {
		slog.WarnContext(ctx, "insufficient balance",
			"user_id", req.UserID,
			"balance", balance.Amount,
			"requested", req.Amount,
		)
		return nil, ErrInsufficientBalance
	}

	// Deduct the amount.
	newBalance, err := s.balanceRepo.Deduct(ctx, tx, req.UserID, req.Amount)
	if err != nil {
		return nil, err
	}

	withdrawal := &model.Withdrawal{
		ID:             uuid.New(),
		UserID:         req.UserID,
		Amount:         req.Amount,
		Currency:       req.Currency,
		Destination:    req.Destination,
		Status:         model.StatusPending,
		IdempotencyKey: req.IdempotencyKey,
		RequestHash:    requestHash,
	}

	if err := s.withdrawalRepo.Create(ctx, tx, withdrawal); err != nil {
		return nil, err
	}

	// Write ledger entry for the debit.
	ledgerEntry := &model.LedgerEntry{
		ID:           uuid.New(),
		UserID:       req.UserID,
		WithdrawalID: withdrawal.ID,
		Type:         "debit",
		Amount:       req.Amount,
		BalanceAfter: newBalance,
		Description:  fmt.Sprintf("withdrawal %s to %s", withdrawal.ID, req.Destination),
	}
	if err := s.ledgerRepo.CreateEntry(ctx, tx, ledgerEntry); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit transaction: %w", err)
	}

	slog.InfoContext(ctx, "withdrawal created",
		"withdrawal_id", withdrawal.ID,
		"user_id", req.UserID,
		"amount", req.Amount,
		"currency", req.Currency,
		"destination", req.Destination,
		"new_balance", newBalance,
	)

	// Re-read from DB to get proper timestamps.
	created, err := s.withdrawalRepo.GetByID(ctx, withdrawal.ID)
	if err != nil {
		return nil, err
	}
	return created, nil
}

func (s *WithdrawalService) GetWithdrawal(ctx context.Context, id uuid.UUID) (*model.Withdrawal, error) {
	w, err := s.withdrawalRepo.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrWithdrawalNotFound
		}
		return nil, err
	}
	return w, nil
}

func (s *WithdrawalService) ConfirmWithdrawal(ctx context.Context, id uuid.UUID) (*model.Withdrawal, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	w, err := s.withdrawalRepo.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrWithdrawalNotFound
		}
		return nil, err
	}

	if w.Status != model.StatusPending {
		return nil, ErrInvalidStatus
	}

	if err := s.withdrawalRepo.UpdateStatus(ctx, tx, id, model.StatusConfirmed); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit transaction: %w", err)
	}

	slog.InfoContext(ctx, "withdrawal confirmed", "withdrawal_id", id)

	return s.withdrawalRepo.GetByID(ctx, id)
}

func (s *WithdrawalService) validateRequest(req model.CreateWithdrawalRequest) error {
	if req.UserID == uuid.Nil {
		return ErrMissingUserID
	}
	if req.Amount.LessThanOrEqual(decimal.Zero) {
		return ErrInvalidAmount
	}
	if req.IdempotencyKey == "" {
		return ErrMissingIdempotency
	}
	if req.Destination == "" {
		return ErrMissingDestination
	}
	if req.Currency != "USDT" {
		return ErrUnsupportedCurrency
	}
	return nil
}

func computeHash(req model.CreateWithdrawalRequest) string {
	data := fmt.Sprintf("%s:%s:%s:%s", req.UserID, req.Amount, req.Currency, req.Destination)
	h := sha256.Sum256([]byte(data))
	return fmt.Sprintf("%x", h)
}
