package cart

import (
	"errors"
	"sync"
	"testing"
)

func TestCART2_ExistingItemIncreasesQuantityNoDuplicateLine(t *testing.T) {
	s := NewStore(map[string]int{"p1": 10})
	if err := s.Add("p1", 2); err != nil {
		t.Fatal(err)
	}
	if err := s.Add("p1", 3); err != nil {
		t.Fatal(err)
	}
	lines := s.Lines()
	if len(lines) != 1 {
		t.Fatalf("want 1 line, got %d", len(lines))
	}
	if lines[0].Quantity != 5 {
		t.Fatalf("want quantity 5, got %d", lines[0].Quantity)
	}
}

func TestCART6_RejectsOverStock(t *testing.T) {
	s := NewStore(map[string]int{"p1": 3})
	if err := s.Add("p1", 2); err != nil {
		t.Fatal(err)
	}
	var over *OverStockError
	if err := s.Add("p1", 2); !errors.As(err, &over) || over.Available != 1 {
		t.Fatalf("want OverStockError{Available: 1}, got %v", err)
	}
	if q := s.Lines()[0].Quantity; q != 2 {
		t.Fatalf("rejected add changed quantity to %d", q)
	}
}

// CART-6 asks for `level: integration` (a real database). This throwaway uses an
// in-memory store; a real backend would run this against Postgres via testcontainers.
func TestCART6_ConcurrentLastItem(t *testing.T) {
	s := NewStore(map[string]int{"p1": 1})
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if s.Add("p1", 1) == nil {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("want exactly 1 successful add of the last item, got %d", wins)
	}
}
