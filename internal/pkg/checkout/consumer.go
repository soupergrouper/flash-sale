package checkout

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

const (
	checkoutGroup = "checkout-group"
)

type Consumer struct {
	rCl         *redis.Client
	db          *pgxpool.Pool
	claimPeriod time.Duration
}

func NewConsumer(rCl *redis.Client, db *pgxpool.Pool, claimPeriod time.Duration) *Consumer {
	return &Consumer{
		rCl:         rCl,
		db:          db,
		claimPeriod: claimPeriod,
	}
}

type checkoutData struct {
	SaleID    string
	ItemID    string
	UserID    string
	Code      string
	CreatedAt time.Time
}

func (c *Consumer) Run(ctx context.Context) {
	if err := c.rCl.XGroupCreateMkStream(ctx, streamKey(), checkoutGroup, "$").Err(); err != nil && !strings.Contains(err.Error(), "BUSYGROUP") {
		log.Printf("Error creating stream group: %v", err)
		panic(err)
	}

	consumer := defaultConsumerName()
	claimTicker := time.NewTicker(c.claimPeriod)
	defer claimTicker.Stop()
	defer func() {
		err := c.rCl.XGroupDelConsumer(ctx, streamKey(), checkoutGroup, consumer).Err()
		if err != nil {
			log.Printf("Error deleting consumer: %v", err)
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case <-claimTicker.C:
			c.autoClaim(ctx, consumer, 5*time.Second, 200)
		default:
		}

		res, err := c.rCl.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group:    checkoutGroup,
			Consumer: consumer,
			Streams:  []string{streamKey(), ">"},
			Block:    5 * time.Second,
			Count:    100,
		}).Result()
		if err != nil {
			if errors.Is(err, redis.Nil) {
				continue
			}
			log.Printf("XREADGROUP error: %v", err)
			continue
		}
		if len(res) == 0 {
			continue
		}

		for _, stream := range res {
			for _, msg := range stream.Messages {
				select {
				case <-ctx.Done():
					return
				default:
				}
				data, err := parseCheckoutData(msg.Values)
				if err != nil {
					log.Printf("Error parsing checkout data: %v", err)
					if ackErr := c.rCl.XAck(ctx, streamKey(), checkoutGroup, msg.ID).Err(); ackErr != nil {
						log.Printf("XACK after parse error failed: %v", ackErr)
					}
					continue
				}
				if err := c.store(ctx, data); err != nil {
					log.Printf("Error storing checkout data: %v", err)
					continue
				}
				if err := c.rCl.XAck(ctx, streamKey(), checkoutGroup, msg.ID).Err(); err != nil {
					log.Printf("XACK failed: %v", err)
				}
			}
		}
	}
}

func (c *Consumer) autoClaim(ctx context.Context, consumer string, minIdle time.Duration, count int64) {
	start := "0-0"
	for {
		msgs, nextStart, err := c.rCl.XAutoClaim(ctx, &redis.XAutoClaimArgs{
			Stream:   streamKey(),
			Group:    checkoutGroup,
			Consumer: consumer,
			MinIdle:  minIdle,
			Start:    start,
			Count:    count,
		}).Result()
		if err != nil {
			if !errors.Is(err, redis.Nil) {
				log.Printf("XAUTOCLAIM error: %v", err)
			}
			return
		}
		if len(msgs) == 0 {
			return
		}
		for _, m := range msgs {
			data, err := parseCheckoutData(m.Values)
			if err != nil {
				log.Printf("Error parsing (claim): %v", err)
				_ = c.rCl.XAck(ctx, streamKey(), checkoutGroup, m.ID).Err()
				continue
			}
			if err := c.store(ctx, data); err != nil {
				log.Printf("Error storing (claim): %v", err)
				continue
			}
			if err := c.rCl.XAck(ctx, streamKey(), checkoutGroup, m.ID).Err(); err != nil {
				log.Printf("XACK (claim) failed: %v", err)
			}
		}
		start = nextStart
		if start == "0-0" {
			return
		}
	}
}

func (c *Consumer) store(ctx context.Context, d checkoutData) error {
	_, err := c.db.Exec(ctx, insertCheckoutSQL, d.SaleID, d.UserID, d.ItemID, d.Code, d.CreatedAt)
	return err
}

var insertCheckoutSQL = `
	INSERT INTO checkouts (sale_id, user_id, item_id, code, created_at)
	VALUES ($1,$2,$3,$4,$5)
	ON CONFLICT (sale_id, code) DO NOTHING
`

func parseCheckoutData(d map[string]interface{}) (checkoutData, error) {
	saleID, ok := toString(d["sale_id"])
	if !ok || saleID == "" {
		return checkoutData{}, fmt.Errorf("sale_id not found in checkout stream message")
	}
	userID, ok := toString(d["user_id"])
	if !ok || userID == "" {
		return checkoutData{}, fmt.Errorf("user_id not found in checkout stream message")
	}
	itemID, ok := toString(d["item_id"])
	if !ok || itemID == "" {
		return checkoutData{}, fmt.Errorf("item_id not found in checkout stream message")
	}
	code, ok := toString(d["code"])
	if !ok || code == "" {
		return checkoutData{}, fmt.Errorf("code not found in checkout stream message")
	}
	tsStr, ok := toString(d["ts"])
	if !ok || tsStr == "" {
		return checkoutData{}, fmt.Errorf("created_at not found in checkout stream message")
	}
	ts, err := time.Parse(time.RFC3339, tsStr)
	if err != nil {
		return checkoutData{}, fmt.Errorf("error parsing created_at: %v", err)
	}

	return checkoutData{
		SaleID:    saleID,
		UserID:    userID,
		ItemID:    itemID,
		Code:      code,
		CreatedAt: ts.UTC(),
	}, nil
}

func toString(v interface{}) (string, bool) {
	if v == nil {
		return "", false
	}
	switch x := v.(type) {
	case string:
		return x, true
	case []byte:
		return string(x), true
	default:
		return fmt.Sprintf("%v", v), true
	}
}

func defaultConsumerName() string {
	if v := os.Getenv("CHECKOUT_CONSUMER"); v != "" {
		return v
	}
	host, _ := os.Hostname()
	if host == "" {
		host = "consumer"
	}
	pid := os.Getpid()
	return fmt.Sprintf("%s-%d", host, pid)
}
