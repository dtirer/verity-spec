import { test } from "node:test";
import assert from "node:assert/strict";
import { QuantityPicker } from "../src/quantity-picker.ts";

test("QP-1: quantity is never less than min_value", () => {
  const p = new QuantityPicker({ min_value: 1, max_value: 5, value: -3 });
  assert.equal(p.value, 1);
  p.decrease();
  assert.equal(p.value, 1);
  p.type("0");
  p.blur();
  assert.equal(p.value, 1);
});

test("QP-2: cannot decrease at min", () => {
  const p = new QuantityPicker({ min_value: 0, max_value: 5, value: 0 });
  assert.equal(p.canDecrease, false);
  p.decrease();
  assert.equal(p.value, 0);
});

test("QP-3: cannot increase at max", () => {
  const p = new QuantityPicker({ max_value: 2, value: 2 });
  assert.equal(p.canIncrease, false);
  p.increase();
  assert.equal(p.value, 2);
});

test("QP-4: user can enter a quantity directly", () => {
  const p = new QuantityPicker({ max_value: 10, value: 1 });
  p.type("7");
  p.blur();
  assert.equal(p.value, 7);
});

test("QP-5: out-of-range entry clamps to the nearest bound on blur", () => {
  const p = new QuantityPicker({ min_value: 2, max_value: 8, value: 5 });

  p.type("20");
  assert.equal(p.value, 5, "no clamping while typing; only on blur");
  p.blur();
  assert.equal(p.value, 8, "above max clamps to max");

  p.type("-4");
  p.blur();
  assert.equal(p.value, 2, "below min clamps to min");

  p.type("8");
  p.blur();
  assert.equal(p.value, 8, "a bound itself is kept");
});
