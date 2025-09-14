package purchase

import (
	"context"
	"fmt"
	"net"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func redisClient(t *testing.T) *redis.Client {
	t.Helper()

	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = "localhost:6379"
	}

	d := net.Dialer{Timeout: 800 * time.Millisecond}
	conn, err := d.Dial("tcp", addr)
	if err != nil {
		t.Skipf("redis not reachable at %s: %v", addr, err)
		return nil
	}
	_ = conn.Close()

	cl := redis.NewClient(&redis.Options{Addr: addr})
	t.Cleanup(func() { _ = cl.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := cl.Ping(ctx).Err(); err != nil {
		t.Fatalf("redis ping failed: %v", err)
	}
	if err := cl.FlushAll(ctx).Err(); err != nil {
		t.Fatalf("flushall failed: %v", err)
	}
	return cl
}

func stockKey(saleID, itemID string) string {
	return "sale:" + saleID + ":item:" + itemID + ":stock"
}

func userLimitKey(saleID, userID string) string {
	return "sale:" + saleID + ":user:" + userID + ":limit"
}

func idempotencyKey(saleID, userID, itemID string) string {
	return fmt.Sprintf("idempotency:%s:%s:%s", saleID, userID, itemID)
}

func seedCode(ctx context.Context, cl *redis.Client, saleID, userID, itemID, code string, consumed bool) error {
	fields := map[string]interface{}{
		"sale_id": saleID,
		"user_id": userID,
		"item_id": itemID,
	}
	if consumed {
		fields["status"] = "consumed"
	}
	return cl.HSet(ctx, codeKey(saleID, code), fields).Err()
}

func Test_Storage_Purchase_OK(t *testing.T) {
	cl := redisClient(t)
	if cl == nil {
		return
	}
	ctx := context.Background()
	s := &Storage{cl: cl}

	sale := "s1"
	user := "u1"
	item := "i1"
	code := "c1"

	if err := seedCode(ctx, cl, sale, user, item, code, false); err != nil {
		t.Fatalf("seed code: %v", err)
	}
	if err := cl.Set(ctx, stockKey(sale, item), 3, 0).Err(); err != nil {
		t.Fatalf("seed stock: %v", err)
	}
	if err := cl.Del(ctx, userLimitKey(sale, user)).Err(); err != nil {
		t.Fatalf("del limit: %v", err)
	}
	if err := cl.Set(ctx, idempotencyKey(sale, user, item), code, 0).Err(); err != nil {
		t.Fatalf("seed idempotency: %v", err)
	}

	if err := s.Purchase(ctx, code, sale, 2); err != nil {
		t.Fatalf("purchase: %v", err)
	}

	st, err := cl.Get(ctx, stockKey(sale, item)).Int()
	if err != nil {
		t.Fatalf("get stock: %v", err)
	}
	if st != 2 {
		t.Fatalf("want stock 2 got %d", st)
	}
	status, err := cl.HGet(ctx, codeKey(sale, code), "status").Result()
	if err != nil {
		t.Fatalf("hget status: %v", err)
	}
	if status != "consumed" {
		t.Fatalf("want consumed got %s", status)
	}
	idxKeyExists, err := cl.Exists(ctx, idempotencyKey(sale, user, item)).Result()
	if err != nil {
		t.Fatalf("exists: %v", err)
	}
	if idxKeyExists != 0 {
		t.Fatalf("want idempotencyKey exists 0, got %d", idxKeyExists)
	}
}

func Test_Storage_Purchase_InvalidCode(t *testing.T) {
	cl := redisClient(t)
	if cl == nil {
		return
	}
	ctx := context.Background()
	s := &Storage{cl: cl}

	if err := s.Purchase(ctx, "nope", "sX", 1); err != ErrInvalidCode {
		t.Fatalf("want ErrInvalidCode got %v", err)
	}
}

func Test_Storage_Purchase_WrongSaleIsInvalid(t *testing.T) {
	cl := redisClient(t)
	if cl == nil {
		return
	}
	ctx := context.Background()
	s := &Storage{cl: cl}

	sale := "s1"
	user := "u1"
	item := "i1"
	code := "c1"

	if err := seedCode(ctx, cl, sale, user, item, code, false); err != nil {
		t.Fatalf("seed code: %v", err)
	}
	if err := cl.Set(ctx, stockKey(sale, item), 1, 0).Err(); err != nil {
		t.Fatalf("seed stock: %v", err)
	}

	if err := s.Purchase(ctx, code, "s2", 1); err != ErrInvalidCode {
		t.Fatalf("want ErrInvalidCode got %v", err)
	}
}

func Test_Storage_Purchase_Consumed(t *testing.T) {
	cl := redisClient(t)
	if cl == nil {
		return
	}
	ctx := context.Background()
	s := &Storage{cl: cl}

	sale := "s1"
	user := "u1"
	item := "i1"
	code := "c1"

	if err := seedCode(ctx, cl, sale, user, item, code, true); err != nil {
		t.Fatalf("seed code: %v", err)
	}
	if err := cl.Set(ctx, stockKey(sale, item), 5, 0).Err(); err != nil {
		t.Fatalf("seed stock: %v", err)
	}

	if err := s.Purchase(ctx, code, sale, 10); err != ErrConsumed {
		t.Fatalf("want ErrConsumed got %v", err)
	}
}

func Test_Storage_Purchase_UserLimit(t *testing.T) {
	cl := redisClient(t)
	if cl == nil {
		return
	}
	ctx := context.Background()
	s := &Storage{cl: cl}

	sale := "s1"
	user := "u1"
	item := "i1"
	code := "c1"

	if err := seedCode(ctx, cl, sale, user, item, code, false); err != nil {
		t.Fatalf("seed code: %v", err)
	}
	if err := cl.Set(ctx, stockKey(sale, item), 5, 0).Err(); err != nil {
		t.Fatalf("seed stock: %v", err)
	}
	if err := cl.Set(ctx, userLimitKey(sale, user), 1, 0).Err(); err != nil {
		t.Fatalf("seed limit: %v", err)
	}

	if err := s.Purchase(ctx, code, sale, 1); err != ErrUserLimit {
		t.Fatalf("want ErrUserLimit got %v", err)
	}
	st, err := cl.Get(ctx, stockKey(sale, item)).Int()
	if err != nil {
		t.Fatalf("get stock: %v", err)
	}
	if st != 5 {
		t.Fatalf("want stock 5 got %d", st)
	}
	uc, err := cl.Get(ctx, userLimitKey(sale, user)).Int()
	if err != nil {
		t.Fatalf("get limit: %v", err)
	}
	if uc != 1 {
		t.Fatalf("want limit 1 got %d", uc)
	}
}

func Test_Storage_Purchase_SoldOut(t *testing.T) {
	cl := redisClient(t)
	if cl == nil {
		return
	}
	ctx := context.Background()
	s := &Storage{cl: cl}

	sale := "s1"
	user := "u1"
	item := "i1"
	code := "c1"

	if err := seedCode(ctx, cl, sale, user, item, code, false); err != nil {
		t.Fatalf("seed code: %v", err)
	}
	if err := cl.Set(ctx, stockKey(sale, item), 0, 0).Err(); err != nil {
		t.Fatalf("seed stock: %v", err)
	}
	if err := cl.Del(ctx, userLimitKey(sale, user)).Err(); err != nil {
		t.Fatalf("del limit: %v", err)
	}

	if err := s.Purchase(ctx, code, sale, 2); err != ErrSoldOut {
		t.Fatalf("want ErrSoldOut got %v", err)
	}
	st, err := cl.Get(ctx, stockKey(sale, item)).Int()
	if err != nil {
		t.Fatalf("get stock: %v", err)
	}
	if st != 0 {
		t.Fatalf("want stock 0 got %d", st)
	}
	uc, err := cl.Get(ctx, userLimitKey(sale, user)).Int()
	if err != nil && err != redis.Nil {
		t.Fatalf("get limit: %v", err)
	}
	if err == nil && uc != 0 {
		t.Fatalf("want limit 0 got %d", uc)
	}
}
