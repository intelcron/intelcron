import { FP_FILTER_LABELS, type FpFilter } from '../../mock/false-positives';
import { ALL_OBSERVABLE_TYPES } from '../../mock/tracked-types';
import {
  choiceParam,
  injectUrlState,
  listParam,
  pageParam,
  sortParam,
  textParam,
  type UrlSort,
} from '../../routing/url-state';
import { LAST_SEEN_LABELS } from '../observables/observable-filters';

/** The columns a Query's Observables sort on (`GET /queries/{id}/observables`). */
export const QUERY_OBSERVABLE_SORT_FIELDS = [
  'observable',
  'type',
  'firstSeen',
  'lastSeen',
  'timesSeen',
] as const;
export const DEFAULT_QUERY_OBSERVABLE_SORT: UrlSort<(typeof QUERY_OBSERVABLE_SORT_FIELDS)[number]> =
  { id: 'firstSeen', desc: true };

/**
 * The URL state of a Query's Observables tab: `show=all` (default: tracked only), search `q`, comma-separated `type`
 * and `seen` (Last seen buckets), `fp` (`include` or `only`; default: hide), `sort` and the 1-based `page`.
 */
export function injectQueryObservablesState() {
  return injectUrlState({
    show: choiceParam(['tracked', 'all'], 'tracked'),
    q: textParam(),
    type: listParam<string>(ALL_OBSERVABLE_TYPES),
    seen: listParam<string>(Object.keys(LAST_SEEN_LABELS)),
    fp: choiceParam(Object.keys(FP_FILTER_LABELS) as FpFilter[], 'hide'),
    asset: listParam<string>(['match']),
    sort: sortParam(QUERY_OBSERVABLE_SORT_FIELDS, DEFAULT_QUERY_OBSERVABLE_SORT),
    page: pageParam(),
  });
}

/** The False positive filter from the Filters dialog's single choice (none: hide). */
export function fpFromDialog(values: readonly string[] | undefined): FpFilter {
  const fp = values?.[0];
  return fp === 'include' || fp === 'only' ? fp : 'hide';
}
