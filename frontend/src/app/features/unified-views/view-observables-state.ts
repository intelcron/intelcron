import { FP_FILTER_LABELS, type FpFilter } from '../../mock/false-positives';
import { CONNECTOR_LABELS } from '../../mock/query-tree';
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

/** The columns a Unified view's Observables sort on (`GET /unified-views/{id}/observables`). */
export const VIEW_OBSERVABLE_SORT_FIELDS = [
  'observable',
  'type',
  'queries',
  'firstSeen',
  'lastSeen',
] as const;
export const DEFAULT_VIEW_OBSERVABLE_SORT: UrlSort<(typeof VIEW_OBSERVABLE_SORT_FIELDS)[number]> = {
  id: 'lastSeen',
  desc: true,
};

/**
 * The URL state of a Unified view's Observables tab: `show=all` (default: the members' tracked types), search `q`,
 * comma-separated `type`, `connector` and `found` (Found by: `all` in the prototype, `several`, `one`), `fp`
 * (`include` or `only`; default: hide), `sort` and the 1-based `page`.
 */
export function injectViewObservablesState() {
  return injectUrlState({
    show: choiceParam(['tracked', 'all'], 'tracked'),
    q: textParam(),
    type: listParam<string>(ALL_OBSERVABLE_TYPES),
    connector: listParam<string>(Object.keys(CONNECTOR_LABELS)),
    found: listParam<string>(['all', 'several', 'one']),
    fp: choiceParam(Object.keys(FP_FILTER_LABELS) as FpFilter[], 'hide'),
    asset: listParam<string>(['match']),
    sort: sortParam(VIEW_OBSERVABLE_SORT_FIELDS, DEFAULT_VIEW_OBSERVABLE_SORT),
    page: pageParam(),
  });
}
