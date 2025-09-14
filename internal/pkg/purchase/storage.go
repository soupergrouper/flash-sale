package purchase

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/redis/go-redis/v9"
)

var (
	ErrInvalidCode = errors.New("invalid code")
	ErrConsumed    = errors.New("code already consumed")
	ErrUserLimit   = errors.New("user limit exceeded")
	ErrSoldOut     = errors.New("sold out")
)

type Storage struct {
	cl *redis.Client
}

func NewStorage(cl *redis.Client) *Storage {
	return &Storage{cl: cl}
}

func (s *Storage) Purchase(ctx context.Context, code, expectedSaleID string, maxPerUserItem int) error {
	keys := []string{codeKey(expectedSaleID, code)}

	res, err := script.Run(ctx, s.cl, keys, expectedSaleID, strconv.Itoa(maxPerUserItem)).Result()
	if err != nil {
		return fmt.Errorf("failed to run the purchase Redis script: %w", err)
	}

	vals, ok := res.([]interface{})
	if !ok || len(vals) != 1 {
		return fmt.Errorf("unexpected reply of the purchase Redis script: %v", res)
	}
	switch purchaseStatus := vals[0].(string); purchaseStatus {
	case "ok":
		return nil
	case "invalid_code":
		return ErrInvalidCode
	case "consumed":
		return ErrConsumed
	case "user_limit":
		return ErrUserLimit
	case "sold_out":
		return ErrSoldOut
	default:
		return fmt.Errorf("unexpected purchase status: %v", purchaseStatus)
	}
}

var script = redis.NewScript(
	`
	local codeKey          = KEYS[1]
	
	local expectedSale     = ARGV[1]
	local maxPerUserItem   = tonumber(ARGV[2])
	
	-- Code existence check
	if redis.call("EXISTS", codeKey) == 0 then
	  return {"invalid_code"}
	end

	local h = redis.call("HMGET", codeKey, "sale_id", "user_id", "item_id", "status")
	local sale        = h[1]
	local user        = h[2]
	local item        = h[3]
	local status      = h[4]
	
	-- Check the checkout data
	if (not sale) or (not user) or (not item) or (sale ~= expectedSale) then
	  return {"invalid_code"}
	end
	
	-- Check if the code is consumed
	if status == "consumed" then
	  return {"consumed"}
	end

	-- Check if the item is valid
	local stockKey = "sale:" .. sale .. ":item:" .. item .. ":stock"
	if redis.call("EXISTS", stockKey) == 0 then
		return {"invalid_code"}
	end
	
	-- Increment user counter, revert if the limit is reached
	local userItemLimitKey = "sale:" .. sale .. ":user:" .. user .. ":limit"
	local newCount = redis.call("INCR", userItemLimitKey)
	if newCount > maxPerUserItem then
	  redis.call("DECR", userItemLimitKey)
	  return {"user_limit"}
	end
	
	-- Decrement stock counter, revert on sold out
	local newStock = redis.call("DECR", stockKey)
	if newStock < 0 then
	  redis.call("INCR", stockKey)
	  redis.call("DECR", userItemLimitKey)
	  return {"sold_out"}
	end

	-- Remove the idempotency key
	local idempotencyKey = "idempotency:" .. sale .. ":" .. user .. ":" .. item
	redis.call("DEL", idempotencyKey)
	
	-- Mark consumed
	redis.call("HSET", codeKey, "status", "consumed")

	return {"ok"}
`)

func codeKey(saleID, code string) string {
	return fmt.Sprintf("sale:%s:code:%s", saleID, code)
}
