package flashsale

import (
	"context"
	"errors"
	"flashsale/internal/pkg/purchase"
	"fmt"
)

type Service struct {
	purchaseStorage purchaseStorage
	checkoutStorage checkoutStorage
	saleGetter      saleGetter
	maxPerUserItem  int
	generateCodeFn  func() (string, error)
}

func NewService(purchaseStorage purchaseStorage, checkoutStorage checkoutStorage, getter saleGetter, maxPerUserItem int, generateCodeFn func() (string, error)) *Service {
	return &Service{
		purchaseStorage: purchaseStorage,
		checkoutStorage: checkoutStorage,
		saleGetter:      getter,
		maxPerUserItem:  maxPerUserItem,
		generateCodeFn:  generateCodeFn,
	}
}

type purchaseStorage interface {
	Purchase(ctx context.Context, code, expectedSaleID string, maxPerUserItem int) error
}

type checkoutStorage interface {
	Checkout(ctx context.Context, userID, itemID, saleID, newCode string) (string, error)
}

type saleGetter interface {
	CurrentSaleID() string
}

var ErrNoItemsLeft = errors.New("no items left")
var ErrCodeNotValid = errors.New("checkout is not valid")
var ErrCodeConsumed = errors.New("code is already consumed")
var ErrPurchaseLimit = errors.New("purchase limit error")

func (s *Service) Checkout(ctx context.Context, userID string, itemID string) (string, error) {
	saleID := s.saleGetter.CurrentSaleID()
	code, err := s.generateCodeFn()
	if err != nil {
		return "", fmt.Errorf("failed to generate code for checkout: %w", err)
	}

	c, err := s.checkoutStorage.Checkout(ctx, userID, itemID, saleID, code)
	if err != nil {
		return "", fmt.Errorf("could not create checkout: %w", err)
	}

	return c, nil
}

func (s *Service) Purchase(ctx context.Context, code string) error {
	saleID := s.saleGetter.CurrentSaleID()
	err := s.purchaseStorage.Purchase(ctx, code, saleID, s.maxPerUserItem)
	if err != nil {
		if errors.Is(err, purchase.ErrInvalidCode) {
			return ErrCodeNotValid
		}
		if errors.Is(err, purchase.ErrSoldOut) {
			return ErrNoItemsLeft
		}
		if errors.Is(err, purchase.ErrUserLimit) {
			return ErrPurchaseLimit
		}
		if errors.Is(err, purchase.ErrConsumed) {
			return ErrCodeConsumed
		}
		return fmt.Errorf("could not purchase item: %w", err)
	}

	return nil
}
