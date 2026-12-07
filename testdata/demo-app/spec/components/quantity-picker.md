# QuantityPicker
id: QP

## Inputs
- max_value: integer, required. Supplied by the parent
- min_value: integer, default 0
- value: current quantity

## Acceptance criteria
- QP-1: Quantity is never less than min_value
  owner: clients
  level: component
- QP-2: IF quantity == min_value → the user cannot decrease it
  owner: clients
  level: component
- QP-3: IF quantity == max_value → the user cannot increase it
  owner: clients
  level: component
- QP-4: The user can enter a quantity directly
  owner: clients
  level: component
  ios: via a numeric keypad sheet
- QP-5: IF an entered value is outside [min_value, max_value] → clamp to the nearest bound when the field loses focus
  owner: clients
  level: component

## Notes
Open questions (not yet answered):
- QP-4/QP-5: what happens on blur when the entered text is not a number? The example web implementation keeps the previous value; that is a guess and should become a criterion.

## Used by

- [[Cart]] CART-1, CART-3
