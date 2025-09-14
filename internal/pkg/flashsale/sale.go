package flashsale

import (
	"fmt"
	"time"
)

type SaleGetter struct {
	now func() time.Time
}

func NewSaleGetter(now func() time.Time) *SaleGetter {
	return &SaleGetter{now: now}
}

func (s SaleGetter) CurrentSaleID() string {
	return fmt.Sprintf("sale_%s", s.now().UTC().Format("2006_01_02_15"))
}

func (s SaleGetter) CurrentItemID() string {
	return fmt.Sprintf("item_%s", s.now().UTC().Format("2006_01_02_15"))
}
