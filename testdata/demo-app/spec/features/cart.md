# Cart
id: CART

## Flow: Add from product page
- CART-1: "Add to cart" uses [[QuantityPicker]] (min 1, max = max_quantity from [[API: Cart]])
  owner: clients
  level: flow
- CART-2: IF item already in cart → increase its quantity, never add a duplicate line
  owner: backend
  level: unit

## Flow: Edit in cart
- CART-3: Each line uses [[QuantityPicker]] (min 0, max = max_quantity)
  owner: clients
  level: flow
- CART-4: Retired example. Kept so the ID is never reused.
  status: removed
- CART-5: Retired example. Kept so the ID is never reused.
  status: removed
- CART-6: Quantity never exceeds stock at checkout
  owner: backend (enforce), clients (prevent via QP-3)
  level: integration

## Notes
Free prose: rationale, edge-case discussion, open questions. Not maintained after ship.

Open questions (example of what the spec review step produces; not yet answered):
- CART-3 allows min 0. Does reaching 0 remove the line immediately, on leaving the cart, or never? The example implementations don't remove it.
- For CART-1, what does "Add to cart" show when max_quantity is 0 (out of stock)?
