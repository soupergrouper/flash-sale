package checkout

import (
	"context"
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

func Test_Storage_Checkout_NewCheckout_PersistsAndReturnsCode(t *testing.T) {
	cl := redisClient(t)
	if cl == nil {
		return
	}
	ctx := context.Background()

	now := time.Unix(1_720_000_000, 0).UTC()
	ttlSec := int64(30)
	s := NewStorage(cl, ttlSec, func() time.Time { return now })

	saleID := "sale-42"
	userID := "user-1"
	itemID := "item-7"
	code := "abc123"

	got, err := s.Checkout(ctx, userID, itemID, saleID, code)
	if err != nil {
		t.Fatalf("Checkout error: %v", err)
	}
	if got != code {
		t.Fatalf("expected code %q, got %q", code, got)
	}

	h, err := cl.HGetAll(ctx, codeKey(saleID, code)).Result()
	if err != nil {
		t.Fatalf("HGetAll: %v", err)
	}
	if h["sale_id"] != saleID {
		t.Fatalf("sale_id mismatch: want %q got %q", saleID, h["sale_id"])
	}
	if h["user_id"] != userID {
		t.Fatalf("user_id mismatch: want %q got %q", userID, h["user_id"])
	}
	if h["item_id"] != itemID {
		t.Fatalf("item_id mismatch: want %q got %q", itemID, h["item_id"])
	}
	if h["created_at"] == "" {
		t.Fatalf("created_at missing")
	}

	ttlLeft, err := cl.TTL(ctx, codeKey(saleID, code)).Result()
	if err != nil {
		t.Fatalf("TTL: %v", err)
	}
	if ttlLeft <= 0 || ttlLeft > time.Duration(ttlSec+5)*time.Second {
		t.Fatalf("unexpected TTL: got %v (ttlSec=%d)", ttlLeft, ttlSec)
	}

	idxVal, err := cl.Get(ctx, idempotencyKey(saleID, userID, itemID)).Result()
	if err != nil {
		t.Fatalf("Get idempotency key: %v", err)
	}
	if idxVal != code {
		t.Fatalf("idempotency value mismatch: want %q got %q", code, idxVal)
	}

	xs, err := cl.XRange(ctx, streamKey(), "-", "+").Result()
	if err != nil {
		t.Fatalf("XRange: %v", err)
	}
	if len(xs) != 1 {
		t.Fatalf("expected 1 stream entry, got %d", len(xs))
	}
	if xs[0].Values["sale_id"] != saleID {
		t.Fatalf("stream sale_id mismatch")
	}
	if xs[0].Values["user_id"] != userID {
		t.Fatalf("stream user_id mismatch")
	}
	if xs[0].Values["item_id"] != itemID {
		t.Fatalf("stream item_id mismatch")
	}
	if xs[0].Values["code"] != code {
		t.Fatalf("stream code mismatch")
	}
	if _, ok := xs[0].Values["ts"]; !ok {
		t.Fatalf("stream ts missing")
	}
}

func Test_Storage_Checkout_Duplicate_ReturnsSameCode_OneStreamEntry(t *testing.T) {
	cl := redisClient(t)
	if cl == nil {
		return
	}
	ctx := context.Background()

	fixedNow := time.Unix(1_720_000_000, 0).UTC()
	ttlSec := int64(20)
	s := NewStorage(cl, ttlSec, func() time.Time { return fixedNow })

	saleID := "sale-42"
	userID := "user-1"
	itemID := "item-7"
	firstCode := "abc123"
	secondCode := "abc456"

	got1, err := s.Checkout(ctx, userID, itemID, saleID, firstCode)
	if err != nil {
		t.Fatalf("first call error: %v", err)
	}
	if got1 != firstCode {
		t.Fatalf("expected first code %q, got %q", firstCode, got1)
	}

	got2, err := s.Checkout(ctx, userID, itemID, saleID, secondCode)
	if err != nil {
		t.Fatalf("second call error: %v", err)
	}
	if got2 != firstCode {
		t.Fatalf("duplicate should return original code %q, got %q", firstCode, got2)
	}

	xs, err := cl.XRange(ctx, streamKey(), "-", "+").Result()
	if err != nil {
		t.Fatalf("XRange: %v", err)
	}
	if len(xs) != 1 {
		t.Fatalf("expected 1 stream entry after duplicate, got %d", len(xs))
	}
}
