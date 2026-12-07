// Package api serves the cart over HTTP, following api/openapi.yaml in the spec.
package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"example.com/backend/cart"
)

type cartBody struct {
	Lines []cart.Line `json:"lines"`
}

type addItem struct {
	ProductID string `json:"product_id"`
	Quantity  int    `json:"quantity"`
}

func NewHandler(s *cart.Store) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /cart", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, cartBody{Lines: s.Lines()})
	})
	mux.HandleFunc("POST /cart/items", func(w http.ResponseWriter, r *http.Request) {
		var in addItem
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		err := s.Add(in.ProductID, in.Quantity)
		var over *cart.OverStockError
		switch {
		case errors.As(err, &over):
			writeJSON(w, http.StatusConflict, map[string]int{"available": over.Available})
		case err != nil:
			http.Error(w, err.Error(), http.StatusBadRequest)
		default:
			writeJSON(w, http.StatusOK, cartBody{Lines: s.Lines()})
		}
	})
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
