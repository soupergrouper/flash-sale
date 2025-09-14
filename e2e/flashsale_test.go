package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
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
	return cl
}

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

func Test_FlashSale(t *testing.T) {
	httpCl := http.Client{Timeout: 100_000 * time.Millisecond}
	db := pgConn(t)
	defer db.Close()
	rCl := redisClient(t)
	defer rCl.Close()

	flashSaleUrl := os.Getenv("FLASHSALE_URL")
	if flashSaleUrl == "" {
		flashSaleUrl = "http://localhost:8080"
	}

	currentItemID := fmt.Sprintf("item_%s", time.Now().UTC().Format("2006_01_02_15"))

	for i := 0; i < 10_000; i++ {
		resp, err := userFlow(t, &httpCl, strconv.Itoa(i), currentItemID, flashSaleUrl)
		if err != nil {
			t.Fatalf("post purchase failed: %v", err)
		}
		if resp.StatusCode != 200 {
			t.Fatalf("post purchase failed: expected status code 200, got %d", resp.StatusCode)
		}
		resp.Body.Close()
	}

	resp, err := userFlow(t, &httpCl, strconv.Itoa(0), currentItemID, flashSaleUrl)
	if err != nil {
		t.Fatalf("post purchase failed: %v", err)
	}
	respM := make(map[string]string, 1)
	err = json.NewDecoder(resp.Body).Decode(&respM)
	if err != nil {
		t.Fatalf("post purchase failed: %v", err)
	}

	status := respM["status"]
	if status != "sold_out" {
		t.Fatalf("status should be sold_out, got %s", status)
	}

	row := db.QueryRow(context.Background(), "SELECT COUNT(*) FROM checkouts")
	var checkoutCount int
	err = row.Scan(&checkoutCount)
	if err != nil {
		t.Fatalf("checkout count failed: %v", err)
	}
	if checkoutCount != 10_001 {
		t.Fatalf("checkout count failed: expected %d, got %d", 10_001, checkoutCount)
	}
}

func userFlow(t *testing.T, httpCl *http.Client, userID, itemID, flashSaleUrl string) (*http.Response, error) {
	params := url.Values{}
	params.Add("item_id", itemID)
	params.Add("user_id", userID)

	checkoutResp, err := httpCl.Post(flashSaleUrl+"/checkout?"+params.Encode(), "application/json", nil)
	if err != nil {
		t.Fatalf("post checkout failed: %v", err)
	}
	if checkoutResp.StatusCode != 200 {
		t.Fatalf("post purchase failed: expected status code 200, got %d", checkoutResp.StatusCode)
	}
	defer checkoutResp.Body.Close()

	checkoutRespM := make(map[string]string, 1)
	err = json.NewDecoder(checkoutResp.Body).Decode(&checkoutRespM)
	if err != nil {
		t.Fatalf("unmarshal checkout failed: %v", err)
		return nil, err
	}

	code := checkoutRespM["code"]
	if code == "" {
		t.Fatalf("no code in checkout")
		return nil, err
	}

	params = url.Values{}
	params.Add("code", code)

	return httpCl.Post(flashSaleUrl+"/purchase?"+params.Encode(), "application/json", nil)
}
