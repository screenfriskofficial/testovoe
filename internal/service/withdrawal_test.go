package service_test

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"golang-interview/internal/model"
	"golang-interview/internal/repository"
	"golang-interview/internal/service"
)

var (
	testPool *pgxpool.Pool
	testSvc  *service.WithdrawalService
	testUser = uuid.MustParse("00000000-0000-0000-0000-000000000001")
)

func TestMain(m *testing.M) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		fmt.Println("TEST_DATABASE_URL not set, skipping integration tests")
		os.Exit(0)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var err error
	testPool, err = pgxpool.New(ctx, dsn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cannot connect to database: %v\n", err)
		os.Exit(1)
	}
	defer testPool.Close()

	if err := testPool.Ping(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "cannot ping database: %v\n", err)
		os.Exit(1)
	}

	balanceRepo := repository.NewBalanceRepo()
	withdrawalRepo := repository.NewWithdrawalRepo(testPool)
	ledgerRepo := repository.NewLedgerRepo()
	testSvc = service.NewWithdrawalService(testPool, balanceRepo, withdrawalRepo, ledgerRepo)

	os.Exit(m.Run())
}

// resetBalance sets the test user's balance to the given value and removes all withdrawals/ledger entries.
func resetBalance(t *testing.T, amount decimal.Decimal) {
	t.Helper()
	ctx := context.Background()
	_, err := testPool.Exec(ctx, `DELETE FROM ledger_entries WHERE user_id = $1`, testUser)
	if err != nil {
		t.Fatalf("reset ledger: %v", err)
	}
	_, err = testPool.Exec(ctx, `DELETE FROM withdrawals WHERE user_id = $1`, testUser)
	if err != nil {
		t.Fatalf("reset withdrawals: %v", err)
	}
	_, err = testPool.Exec(ctx, `UPDATE balances SET amount = $1, updated_at = now() WHERE user_id = $2`, amount, testUser)
	if err != nil {
		t.Fatalf("reset balance: %v", err)
	}
}

func getBalance(t *testing.T) decimal.Decimal {
	t.Helper()
	var amount decimal.Decimal
	err := testPool.QueryRow(context.Background(), `SELECT amount FROM balances WHERE user_id = $1`, testUser).Scan(&amount)
	if err != nil {
		t.Fatalf("get balance: %v", err)
	}
	return amount
}

func TestCreateWithdrawal_Success(t *testing.T) {
	resetBalance(t, decimal.NewFromInt(1000))

	req := model.CreateWithdrawalRequest{
		UserID:         testUser,
		Amount:         decimal.NewFromInt(100),
		Currency:       "USDT",
		Destination:    "0xabc123",
		IdempotencyKey: uuid.NewString(),
	}

	w, err := testSvc.CreateWithdrawal(context.Background(), req)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if w.Status != model.StatusPending {
		t.Errorf("expected status pending, got: %s", w.Status)
	}
	if !w.Amount.Equal(req.Amount) {
		t.Errorf("expected amount %s, got: %s", req.Amount, w.Amount)
	}
	if w.UserID != testUser {
		t.Errorf("expected user_id %s, got: %s", testUser, w.UserID)
	}

	balance := getBalance(t)
	expected := decimal.NewFromInt(900)
	if !balance.Equal(expected) {
		t.Errorf("expected balance %s, got: %s", expected, balance)
	}
}

func TestCreateWithdrawal_InsufficientBalance(t *testing.T) {
	resetBalance(t, decimal.NewFromInt(50))

	req := model.CreateWithdrawalRequest{
		UserID:         testUser,
		Amount:         decimal.NewFromInt(100),
		Currency:       "USDT",
		Destination:    "0xabc123",
		IdempotencyKey: uuid.NewString(),
	}

	_, err := testSvc.CreateWithdrawal(context.Background(), req)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if err != service.ErrInsufficientBalance {
		t.Errorf("expected ErrInsufficientBalance, got: %v", err)
	}

	balance := getBalance(t)
	expected := decimal.NewFromInt(50)
	if !balance.Equal(expected) {
		t.Errorf("balance should be unchanged: expected %s, got: %s", expected, balance)
	}
}

func TestCreateWithdrawal_Idempotency_SamePayload(t *testing.T) {
	resetBalance(t, decimal.NewFromInt(1000))

	key := uuid.NewString()
	req := model.CreateWithdrawalRequest{
		UserID:         testUser,
		Amount:         decimal.NewFromInt(100),
		Currency:       "USDT",
		Destination:    "0xabc123",
		IdempotencyKey: key,
	}

	w1, err := testSvc.CreateWithdrawal(context.Background(), req)
	if err != nil {
		t.Fatalf("first call: %v", err)
	}

	w2, err := testSvc.CreateWithdrawal(context.Background(), req)
	if err != nil {
		t.Fatalf("second call: %v", err)
	}

	if w1.ID != w2.ID {
		t.Errorf("idempotent calls should return the same withdrawal: %s != %s", w1.ID, w2.ID)
	}

	// Balance should only be deducted once.
	balance := getBalance(t)
	expected := decimal.NewFromInt(900)
	if !balance.Equal(expected) {
		t.Errorf("expected balance %s (single deduction), got: %s", expected, balance)
	}
}

func TestCreateWithdrawal_Idempotency_DifferentPayload(t *testing.T) {
	resetBalance(t, decimal.NewFromInt(1000))

	key := uuid.NewString()
	req1 := model.CreateWithdrawalRequest{
		UserID:         testUser,
		Amount:         decimal.NewFromInt(100),
		Currency:       "USDT",
		Destination:    "0xabc123",
		IdempotencyKey: key,
	}

	_, err := testSvc.CreateWithdrawal(context.Background(), req1)
	if err != nil {
		t.Fatalf("first call: %v", err)
	}

	// Same key, different amount.
	req2 := model.CreateWithdrawalRequest{
		UserID:         testUser,
		Amount:         decimal.NewFromInt(200),
		Currency:       "USDT",
		Destination:    "0xabc123",
		IdempotencyKey: key,
	}

	_, err = testSvc.CreateWithdrawal(context.Background(), req2)
	if err == nil {
		t.Fatal("expected error for mismatched payload")
	}
	if err != service.ErrIdempotencyConflict {
		t.Errorf("expected ErrIdempotencyConflict, got: %v", err)
	}
}

func TestCreateWithdrawal_Concurrent(t *testing.T) {
	resetBalance(t, decimal.NewFromInt(100))

	const goroutines = 10
	amount := decimal.NewFromInt(60)

	var wg sync.WaitGroup
	results := make(chan error, goroutines)

	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			req := model.CreateWithdrawalRequest{
				UserID:         testUser,
				Amount:         amount,
				Currency:       "USDT",
				Destination:    fmt.Sprintf("0xaddr_%d", idx),
				IdempotencyKey: uuid.NewString(),
			}
			_, err := testSvc.CreateWithdrawal(context.Background(), req)
			results <- err
		}(i)
	}

	wg.Wait()
	close(results)

	var successes, failures int
	for err := range results {
		if err == nil {
			successes++
		} else {
			failures++
		}
	}

	if successes != 1 {
		t.Errorf("expected exactly 1 successful withdrawal, got: %d", successes)
	}
	if failures != goroutines-1 {
		t.Errorf("expected %d failures, got: %d", goroutines-1, failures)
	}

	balance := getBalance(t)
	expected := decimal.NewFromInt(40) // 100 - 60
	if !balance.Equal(expected) {
		t.Errorf("expected final balance %s, got: %s", expected, balance)
	}
}
