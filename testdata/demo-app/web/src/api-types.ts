// Stand-in for types generated from ../spec/api/openapi.yaml (a real repo would
// generate this file, e.g. with openapi-typescript, never hand-write it).

export interface CartLine {
  product_id: string;
  quantity: number;
  max_quantity: number;
}

export interface Cart {
  lines: CartLine[];
}
