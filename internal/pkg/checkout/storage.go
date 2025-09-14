package checkout

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

type Storage struct {
	cl     *redis.Client
	ttlSec int64
	now    func() time.Time
}

type Data struct {
	Code   string
	UserID string
	ItemID string
	IsUsed bool

	createdAt time.Time
}

func NewStorage(cl *redis.Client, ttlSec int64, now func() time.Time) *Storage {
	return &Storage{
		cl:     cl,
		ttlSec: ttlSec,
		now:    now,
	}
}

func (s *Storage) Checkout(ctx context.Context, userID, itemID, saleID, newCode string) (string, error) {
	keys := []string{codeKey(saleID, newCode), idempotencyKey(saleID, userID, itemID), streamKey()}

	res, err := script.Run(ctx, s.cl, keys, newCode, saleID, userID, itemID, s.now(), s.ttlSec).Result()
	if err != nil {
		return "", fmt.Errorf("failed to run the checkout Redis script: %w", err)
	}

	vals, ok := res.([]interface{})
	if !ok || len(vals) != 2 {
		return "", fmt.Errorf("unexpected reply of the checkout Redis script: %v", res)
	}
	storedCode := vals[1].(string)

	return storedCode, nil
}

// TODO: Add a code uniqueness check
var script = redis.NewScript(
	`
	local codeKey        = KEYS[1]
	local idxKey         = KEYS[2]
	local checkoutStream = KEYS[3]
	
	local code     = ARGV[1]
	local sale     = ARGV[2]
	local user     = ARGV[3]
	local item     = ARGV[4]
	local nowMs    = ARGV[5]
	local ttlSec   = ARGV[6]
	
	-- Check if the checkout exists
	local existing = redis.call("GET", idxKey)
	if existing then
		return {"duplicate", existing}
	end
	
	-- Create a checkout
	redis.call("HSET", codeKey,
		"sale_id", sale,
		"user_id", user,
		"item_id", item,
		"created_at", nowMs)
	redis.call("EXPIRE", codeKey, ttlSec)
	
	-- Create an idempotency key
	redis.call("SET", idxKey, code, "EX", ttlSec)
	
	-- Log the checkout
	redis.call("XADD", checkoutStream, "*",
		"sale_id", sale,
		"user_id", user,
		"item_id", item,
		"code", code,
		"ts", nowMs)
	
	return {"ok", code}
`)

func codeKey(saleID, code string) string {
	return fmt.Sprintf("sale:%s:code:%s", saleID, code)
}

func idempotencyKey(saleID, userID, itemID string) string {
	return fmt.Sprintf("idempotency:%s:%s:%s", saleID, userID, itemID)
}

func streamKey() string {
	return "stream:checkout"
}
