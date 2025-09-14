package server

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

type Server struct {
	flashSaleService flashSaleService
}

type flashSaleService interface {
	Checkout(ctx context.Context, userID string, itemID string) (string, error)
	Purchase(ctx context.Context, code string) error
}

func NewServer(flashSaleService flashSaleService) *Server {
	return &Server{
		flashSaleService: flashSaleService,
	}
}

func (s *Server) Serve(ctx context.Context) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/checkout", s.checkoutHandler)
	mux.HandleFunc("/purchase", s.purchaseHandler)

	srv := &http.Server{
		Addr:    ":8080",
		Handler: mux,
	}

	srvErrC := make(chan error)

	go func() {
		srvErrC <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}

	select {
	case err := <-srvErrC:
		return fmt.Errorf("server error: %w", err)
	case <-ctx.Done():
		err := gracefulShutdown(srv)
		if err != nil {
			return fmt.Errorf("failed to shutdown the server gracefully: %w", err)
		}
	}

	return nil
}

func gracefulShutdown(srv *http.Server) error {
	timeoutCtx, timeoutCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer timeoutCancel()
	err := srv.Shutdown(timeoutCtx)
	if err != nil {
		return fmt.Errorf("error during server shutdown: %w", err)
	}

	return nil
}
