package main

import (
	"context"
	"flashsale/internal/pkg/checkout"
	"flashsale/internal/pkg/code"
	"flashsale/internal/pkg/flashsale"
	"flashsale/internal/pkg/purchase"
	"flashsale/internal/pkg/sale"
	"flashsale/internal/pkg/server"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

const (
	saleDuration   = 1 * time.Hour
	maxPerUserItem = 10
	saleStock      = 10_000
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	rCl := redis.NewClient(&redis.Options{
		Addr: os.Getenv("REDIS_ADDR"),
	})
	for i := 0; ; i++ {
		err := rCl.Ping(ctx).Err()
		if err != nil {
			if i < 4 {
				time.Sleep(5 * time.Second)
				continue
			}
			panic("failed to connect to redis: " + err.Error())
		}
		break
	}

	db, err := pgxpool.New(ctx, os.Getenv("POSTGRES_DSN"))
	if err != nil {
		panic("failed to connect to postgres: " + err.Error())
	}
	for i := 0; ; i++ {
		err = db.Ping(ctx)
		if err != nil {
			if i < 4 {
				time.Sleep(5 * time.Second)
				continue
			}
			panic("failed to connect to postgres: " + err.Error())
		}
		break
	}

	checkoutConsumer := checkout.NewConsumer(rCl, db, 15*time.Second)
	go checkoutConsumer.Run(ctx)

	saleGetter := flashsale.NewSaleGetter(time.Now)
	saleStarter := sale.NewStarter(rCl, time.Now, saleStock, saleDuration, saleGetter)

	go saleStarter.Run(ctx)

	checkoutStorage := checkout.NewStorage(rCl, int64(saleDuration.Seconds()), time.Now)
	purchaseStorage := purchase.NewStorage(rCl)

	flashSaleService := flashsale.NewService(purchaseStorage, checkoutStorage, flashsale.NewSaleGetter(time.Now), maxPerUserItem, code.GenerateCode)

	srv := server.NewServer(flashSaleService)
	err = srv.Serve(ctx)
	if err != nil {
		panic(err)
	}

	<-ctx.Done()
}
