import type { Query } from '../../data-access/queries-api';

/** Confidence levels in order, with their labels (docs/PRODUCT.md: Confidence). */
export const CONFIDENCE_OPTIONS: readonly { value: Query['confidence']; label: string }[] = [
  { value: 'low', label: 'Low' },
  { value: 'medium', label: 'Medium' },
  { value: 'high', label: 'High' },
];

/** TLP 2.0 markings from most to least shareable (docs/PRODUCT.md: TLP marking). */
export const TLP_OPTIONS: readonly { value: Query['tlp']; label: string }[] = [
  { value: 'clear', label: 'TLP:CLEAR' },
  { value: 'green', label: 'TLP:GREEN' },
  { value: 'amber', label: 'TLP:AMBER' },
  { value: 'amber-strict', label: 'TLP:AMBER+STRICT' },
  { value: 'red', label: 'TLP:RED' },
];

export const confidenceLabel = (c: Query['confidence']): string =>
  CONFIDENCE_OPTIONS.find((o) => o.value === c)?.label ?? c;
export const tlpLabel = (t: Query['tlp']): string =>
  TLP_OPTIONS.find((o) => o.value === t)?.label ?? t;
