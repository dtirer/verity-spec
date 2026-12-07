// QuantityPicker (components/quantity-picker.md). Throwaway: the state logic only.
// A real web component would be tested with Vitest + Testing Library.

export interface QuantityPickerProps {
  max_value: number;
  min_value?: number;
  value: number;
}

export class QuantityPicker {
  readonly min: number;
  readonly max: number;
  value: number;
  draft: string | null = null; // text being typed (QP-4), applied on blur (QP-5)

  constructor(props: QuantityPickerProps) {
    this.min = props.min_value ?? 0;
    this.max = props.max_value;
    this.value = this.clamp(props.value); // QP-1
  }

  get canDecrease(): boolean {
    return this.value > this.min; // QP-2
  }

  get canIncrease(): boolean {
    return this.value < this.max; // QP-3
  }

  decrease(): void {
    if (this.canDecrease) this.value -= 1;
  }

  increase(): void {
    if (this.canIncrease) this.value += 1;
  }

  type(text: string): void {
    this.draft = text; // QP-4
  }

  blur(): void {
    if (this.draft === null) return;
    const n = Number.parseInt(this.draft, 10);
    this.draft = null;
    if (Number.isNaN(n)) return; // non-numeric input keeps the old value
    this.value = this.clamp(n); // QP-5
  }

  private clamp(n: number): number {
    return Math.min(this.max, Math.max(this.min, n));
  }
}
