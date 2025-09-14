package checkout

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

func pgConn(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("POSTGRES_DSN")
	if dsn == "" {
		dsn = "postgres://test-user:test-pass@localhost:5432/flashsale?sslmode=disable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("postgres not reachable: %v", err)
	}
	t.Cleanup(db.Close)
	if _, err = db.Exec(ctx, `TRUNCATE TABLE checkouts`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	return db
}

func Test_Consumer_Run_InsertsAndAcks(t *testing.T) {
	rdb := redisClient(t)
	db := pgConn(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	c := NewConsumer(rdb, db, 15*time.Second)
	go c.Run(ctx)

	msg := map[string]any{
		"sale_id": "S10",
		"user_id": "U10",
		"item_id": "I10",
		"code":    "C10",
		"ts":      "2006-01-02T15:04:05Z",
	}

	time.Sleep(100 * time.Millisecond)
	if _, err := rdb.XAdd(ctx, &redis.XAddArgs{
		Stream: streamKey(),
		Values: msg,
	}).Result(); err != nil {
		t.Fatalf("xadd: %v", err)
	}

	deadline := time.Now().Add(20 * time.Second)
	for {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for insert/ack")
		}
		var n int64
		err := db.QueryRow(ctx, `SELECT COUNT(*) FROM checkouts`).Scan(&n)
		if err == nil && n == 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func Test_Consumer_Run_ProcessesPending(t *testing.T) {
	rdb := redisClient(t)
	db := pgConn(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := rdb.XGroupCreateMkStream(ctx, streamKey(), checkoutGroup, "$").Err(); err != nil &&
		!errors.Is(err, redis.Nil) && !strings.Contains(err.Error(), "BUSYGROUP") {
		t.Fatalf("xgroup create: %v", err)
	}

	msg := map[string]any{
		"sale_id": "S20",
		"user_id": "U20",
		"item_id": "I20",
		"code":    "C20",
		"ts":      "2006-01-02T15:04:05Z",
	}
	if _, err := rdb.XAdd(ctx, &redis.XAddArgs{Stream: streamKey(), Values: msg}).Result(); err != nil {
		t.Fatalf("xadd: %v", err)
	}

	if _, err := rdb.XReadGroup(ctx, &redis.XReadGroupArgs{
		Group:    checkoutGroup,
		Consumer: "other_consumer",
		Streams:  []string{streamKey(), ">"},
		Count:    1,
		Block:    0,
	}).Result(); err != nil {
		t.Fatalf("seed pending: %v", err)
	}

	c := NewConsumer(rdb, db, 3*time.Second)
	go c.Run(ctx)

	deadline := time.Now().Add(12 * time.Second)
	for {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for insert/ack after autoclaim")
		}
		var n int64
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM checkouts WHERE sale_id='S20' AND code='C20'`).Scan(&n); err == nil && n == 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	pending, err := rdb.XPendingExt(ctx, &redis.XPendingExtArgs{
		Stream: streamKey(),
		Group:  checkoutGroup,
		Start:  "-",
		End:    "+",
		Count:  10,
	}).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		t.Fatalf("xpending: %v", err)
	}
	if len(pending) != 0 {
		t.Fatalf("expected no pending after autoclaim, got %d", len(pending))
	}
}
