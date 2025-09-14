package sale

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

type Starter struct {
	cl         *redis.Client
	now        func() time.Time
	stock      int
	interval   time.Duration
	saleGetter saleGetter
}

func NewStarter(cl *redis.Client, now func() time.Time, stock int, interval time.Duration, saleGetter saleGetter) *Starter {
	return &Starter{
		cl:         cl,
		now:        now,
		stock:      stock,
		interval:   interval,
		saleGetter: saleGetter,
	}
}

type saleGetter interface {
	CurrentSaleID() string
	CurrentItemID() string
}

func (s Starter) Run(ctx context.Context) {
	err := s.startSale(ctx)
	if err != nil {
		log.Println("failed to start sale:", err)
	}

	for {
		next := s.now().Truncate(s.interval).Add(s.interval)

		if err := sleepUntil(ctx, next); err != nil {
			return
		}
		if err := ctx.Err(); err != nil {
			return
		}

		err = s.startSale(ctx)
		if err != nil {
			log.Println("failed to start sale:", err)
		}
	}
}

func (s Starter) startSale(ctx context.Context) error {
	res := s.cl.SetNX(ctx, stockKey(s.saleGetter.CurrentSaleID(),
		s.saleGetter.CurrentItemID()), strconv.Itoa(s.stock), 2*s.interval)
	if err := res.Err(); err != nil {
		return err
	}
	log.Printf("Sale %s started", s.saleGetter.CurrentSaleID())

	return nil
}

func sleepUntil(ctx context.Context, t time.Time) error {
	d := time.Until(t)
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func stockKey(saleID, itemID string) string {
	return fmt.Sprintf("sale:%s:item:%s:stock", saleID, itemID)
}
