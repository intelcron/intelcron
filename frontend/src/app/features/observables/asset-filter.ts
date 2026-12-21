import type { FilterField } from 'ui';

/** The asset filter's one value: only Observables that match an Asset (docs/PRODUCT.md: Asset). */
export const ASSET_MATCH = 'match';

/** The Filters dialog's "Matches an Asset" field, with how many Observables match (after the False positive filter). */
export function assetFilterField(matches: number | undefined): FilterField {
  return {
    key: 'asset',
    label: 'Assets',
    options: [{ value: ASSET_MATCH, label: 'Matches an Asset', count: matches ?? 0 }],
  };
}

/** The `asset` request parameter for the list and the export (undefined: every Observable). */
export function assetParam(values: readonly string[]): 'match' | undefined {
  return values.includes(ASSET_MATCH) ? ASSET_MATCH : undefined;
}
