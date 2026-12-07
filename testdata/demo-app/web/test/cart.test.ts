// Throwaway flow tests. A real web repo would use Playwright against a mock
// backend generated from api/openapi.yaml.
import { test } from "node:test";
import assert from "node:assert/strict";
import { addToCartPicker, cartLinePicker } from "../src/cart.ts";

test("CART-1: add to cart uses QuantityPicker with min 1 and API max_quantity", () => {
  const p = addToCartPicker({ max_quantity: 4 });
  assert.equal(p.min, 1);
  assert.equal(p.max, 4);
  assert.equal(p.canDecrease, false);
});

test("CART-3: cart line uses QuantityPicker with min 0 and max_quantity", () => {
  const p = cartLinePicker({ product_id: "p1", quantity: 1, max_quantity: 3 });
  assert.equal(p.min, 0);
  assert.equal(p.max, 3);
  p.decrease();
  assert.equal(p.value, 0);
});

test("CART-6: client prevents exceeding stock via QP-3", () => {
  const p = cartLinePicker({ product_id: "p1", quantity: 3, max_quantity: 3 });
  assert.equal(p.canIncrease, false);
  p.type("8");
  p.blur();
  assert.equal(p.value, 3);
});
