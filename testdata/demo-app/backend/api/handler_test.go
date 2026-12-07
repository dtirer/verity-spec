package api

// Throwaway contract tests. A real backend would validate responses against
// api/openapi.yaml with Schemathesis or a similar tool.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"example.com/backend/cart"
)

func do(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAPICART1_GetCartReturnsLinesWithMaxQuantity(t *testing.T) {
	s := cart.NewStore(map[string]int{"p1": 7})
	_ = s.Add("p1", 2)
	rec := do(t, NewHandler(s), "GET", "/cart", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	var body struct {
		Lines []map[string]any `json:"lines"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Lines) != 1 {
		t.Fatalf("want 1 line, got %d", len(body.Lines))
	}
	for _, field := range []string{"product_id", "quantity", "max_quantity"} {
		if _, ok := body.Lines[0][field]; !ok {
			t.Errorf("line is missing %q", field)
		}
	}
	if body.Lines[0]["max_quantity"] != float64(7) {
		t.Errorf("max_quantity = %v, want 7", body.Lines[0]["max_quantity"])
	}
}

func TestAPICART2_OverStockReturns409WithAvailable(t *testing.T) {
	s := cart.NewStore(map[string]int{"p1": 3})
	rec := do(t, NewHandler(s), "POST", "/cart/items", `{"product_id":"p1","quantity":5}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status %d, want 409", rec.Code)
	}
	var body map[string]int
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["available"] != 3 {
		t.Fatalf("available = %d, want 3", body["available"])
	}
}
