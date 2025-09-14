package server

import (
	"encoding/json"
	"errors"
	"flashsale/internal/pkg/flashsale"
	"fmt"
	"log"
	"net/http"
)

func (s *Server) checkoutHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	itemID, userID := r.URL.Query().Get("item_id"), r.URL.Query().Get("user_id")
	code, err := s.flashSaleService.Checkout(r.Context(), userID, itemID)
	if err != nil {
		log.Printf("flashSaleService.Checkout: %v", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	resp, err := json.Marshal(checkoutResp{Code: code})
	if err != nil {
		log.Printf("json.Marshal: %v", err)
	}
	_, err = w.Write(resp)
	if err != nil {
		fmt.Printf("error writing response: %v", err)
	}
}

type checkoutResp struct {
	Code string `json:"code"`
}

func (s *Server) purchaseHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}

	code := r.URL.Query().Get("code")
	pr := purchaseResp{Status: "ok"}
	statusCode := http.StatusOK
	err := s.flashSaleService.Purchase(r.Context(), code)
	if err != nil {
		log.Printf("flashSaleService.Purchase: %v", err)
		switch {
		case errors.Is(err, flashsale.ErrCodeConsumed):
			pr.Status = "consumed"
			statusCode = http.StatusBadRequest
		case errors.Is(err, flashsale.ErrPurchaseLimit):
			pr.Status = "limit"
		case errors.Is(err, flashsale.ErrNoItemsLeft):
			pr.Status = "sold_out"
		case errors.Is(err, flashsale.ErrCodeNotValid):
			pr.Status = "not_valid"
			statusCode = http.StatusBadRequest
		default:
			pr.Status = "error"
			statusCode = http.StatusInternalServerError
		}
	}
	resp, errM := json.Marshal(pr)
	if errM != nil {
		log.Printf("json.Marshal: %v", err)
	}
	if err != nil {
		http.Error(w, string(resp), statusCode)
		return
	}

	_, err = w.Write(resp)
	if err != nil {
		log.Printf("error writing response: %v", err)
	}
}

type purchaseResp struct {
	Status string `json:"status"`
}
