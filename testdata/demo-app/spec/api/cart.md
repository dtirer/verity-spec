# API: Cart
id: API-CART
openapi: GET /cart, POST /cart/items

## Acceptance criteria
- API-CART-1: GET /cart returns each line with product_id, quantity and max_quantity
  owner: backend
  level: contract
- API-CART-2: IF requested quantity > stock → 409 with the available quantity in the body
  owner: backend
  level: contract

## Used by

- [[Cart]] CART-1
