// Cart flows (features/cart.md). Throwaway: builds the pickers each flow uses.
import type { CartLine } from "./api-types.ts";
import { QuantityPicker } from "./quantity-picker.ts";

// CART-1: "Add to cart" uses QuantityPicker (min 1, max = max_quantity from the API).
export function addToCartPicker(product: { max_quantity: number }): QuantityPicker {
  return new QuantityPicker({ min_value: 1, max_value: product.max_quantity, value: 1 });
}

// CART-3: each cart line uses QuantityPicker (min 0, max = max_quantity).
// CART-6 (clients: prevent via QP-3): max comes from the API's max_quantity.
export function cartLinePicker(line: CartLine): QuantityPicker {
  return new QuantityPicker({ min_value: 0, max_value: line.max_quantity, value: line.quantity });
}
