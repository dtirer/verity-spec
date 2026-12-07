// Package cart is a throwaway in-memory cart used to prove verity check end to end.
// A real backend would use a database; see CART-6's `level: integration`.
package cart

import (
	"errors"
	"sort"
	"sync"
)

// OverStockError is returned when a quantity would exceed stock (CART-6, API-CART-2).
type OverStockError struct{ Available int }

func (e *OverStockError) Error() string { return "quantity exceeds stock" }

// ErrInvalidQuantity is returned for quantities below 1.
var ErrInvalidQuantity = errors.New("quantity must be at least 1")

type Line struct {
	ProductID   string `json:"product_id"`
	Quantity    int    `json:"quantity"`
	MaxQuantity int    `json:"max_quantity"`
}

type Store struct {
	mu    sync.Mutex
	stock map[string]int
	lines map[string]int
}

func NewStore(stock map[string]int) *Store {
	s := &Store{stock: map[string]int{}, lines: map[string]int{}}
	for k, v := range stock {
		s.stock[k] = v
	}
	return s
}

// Add puts qty of a product in the cart. An existing line grows instead of
// being duplicated (CART-2). The total never exceeds stock (CART-6).
func (s *Store) Add(productID string, qty int) error {
	if qty < 1 {
		return ErrInvalidQuantity
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	available := s.stock[productID] - s.lines[productID]
	if qty > available {
		return &OverStockError{Available: available}
	}
	s.lines[productID] += qty
	return nil
}

// Lines returns the cart with each line's max_quantity (API-CART-1).
func (s *Store) Lines() []Line {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Line, 0, len(s.lines))
	for id, q := range s.lines {
		out = append(out, Line{ProductID: id, Quantity: q, MaxQuantity: s.stock[id]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ProductID < out[j].ProductID })
	return out
}
