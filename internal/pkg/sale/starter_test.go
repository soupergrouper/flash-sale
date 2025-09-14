package sale

import (
	"context"
	"net"
	"os"
	"strconv"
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
		t.Fatalf("redis not reachable at %s: %v", addr, err)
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

type mockSaleGetter struct {
	SaleID string
	ItemID string
}

func (m *mockSaleGetter) CurrentSaleID() string {
	return m.SaleID
}
func (m *mockSaleGetter) CurrentItemID() string {
	return m.ItemID
}

func collectKeys(ctx context.Context, cl *redis.Client, pattern string) ([]string, error) {
	var out []string
	iter := cl.Scan(ctx, 0, pattern, 1000).Iterator()
	for iter.Next(ctx) {
		out = append(out, iter.Val())
	}
	if err := iter.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func TestStarter_SeedsOnStartAndNextInterval(t *testing.T) {
	cl := redisClient(t)
	if cl == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	interval := 500 * time.Millisecond
	now := time.Now
	stock := 1000

	mg := &mockSaleGetter{SaleID: "sale_1", ItemID: "item_1"}

	s := Starter{
		cl:         cl,
		now:        now,
		stock:      stock,
		interval:   interval,
		saleGetter: mg,
	}

	go s.Run(ctx)

	time.Sleep(50 * time.Millisecond)

	k1 := stockKey("sale_1", "item_1")
	val1, err := cl.Get(ctx, k1).Result()
	if err != nil {
		t.Fatalf("get k1: %v", err)
	}
	if val1 != strconv.Itoa(stock) {
		t.Fatalf("stock mismatch k1: want %d got %s", stock, val1)
	}
	ttl1, err := cl.TTL(ctx, k1).Result()
	if err != nil {
		t.Fatalf("ttl k1: %v", err)
	}
	if ttl1 <= 0 || ttl1 > 3*interval {
		t.Fatalf("unexpected ttl k1: %v", ttl1)
	}

	mg.SaleID = "sale_2"
	mg.ItemID = "item_2"

	time.Sleep(interval)

	k2 := stockKey("sale_2", "item_2")
	val2, err := cl.Get(ctx, k2).Result()
	if err != nil {
		t.Fatalf("get k2: %v", err)
	}
	if val2 != strconv.Itoa(stock) {
		t.Fatalf("stock mismatch k2: want %d got %s", stock, val2)
	}

	keys, err := collectKeys(ctx, cl, "sale:*:item:*:stock")
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(keys) < 2 {
		t.Fatalf("expected at least 2 seeded keys, got %d", len(keys))
	}
}

func TestStarter_Idempotent_WithTwoStarters(t *testing.T) {
	cl := redisClient(t)
	if cl == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	interval := 100 * time.Millisecond
	now := time.Now
	stock := 3

	mg := &mockSaleGetter{ItemID: "item_1", SaleID: "sale_1"}

	s1 := Starter{cl: cl, now: now, stock: stock, interval: interval, saleGetter: mg}
	s2 := Starter{cl: cl, now: now, stock: stock, interval: interval, saleGetter: mg}

	go s1.Run(ctx)
	go s2.Run(ctx)

	time.Sleep(60 * time.Millisecond)

	k := stockKey("sale_1", "item_1")
	exists, err := cl.Exists(ctx, k).Result()
	if err != nil {
		t.Fatalf("exists: %v", err)
	}
	if exists != 1 {
		t.Fatalf("expected %s to exist", k)
	}
	val, err := cl.Get(ctx, k).Result()
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if val != strconv.Itoa(stock) {
		t.Fatalf("stock mismatch: want %d got %s", stock, val)
	}
}
