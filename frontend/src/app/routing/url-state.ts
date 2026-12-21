import { computed, inject, type Signal } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router } from '@angular/router';

/**
 * One query parameter of a page's URL state (ADR-0009 format): how to read it and how to write it.
 * `parse` never throws: a missing, invalid or unknown value gives the default. `serialize` gives `null` for the
 * default, so default values stay out of the URL.
 */
export interface UrlParam<T> {
  readonly parse: (raw: string | null) => T;
  readonly serialize: (value: T) => string | null;
  /** The page number: reset to 1 when any other parameter changes; a change of only the page adds a history entry. */
  readonly isPage?: true;
}

/** A sort on one column, as TanStack Table's `SortingState` holds it. */
export interface UrlSort<F extends string = string> {
  readonly id: F;
  readonly desc: boolean;
}

/** Free text (e.g. `q`); empty or whitespace only is the default. */
export function textParam(): UrlParam<string> {
  return {
    parse: (raw) => raw ?? '',
    serialize: (value) => (value.trim() ? value : null),
  };
}

/**
 * Comma-separated values (`connector=shodan,censys`). With `allowed`, unknown values are dropped; duplicates and
 * empty items always are. No values is the default.
 */
export function listParam<T extends string = string>(
  allowed?: readonly T[],
): UrlParam<readonly T[]> {
  return {
    parse: (raw) => {
      const values = (raw ?? '').split(',').filter(Boolean);
      return [...new Set(allowed ? values.filter((v) => allowed.includes(v as T)) : values)] as T[];
    },
    serialize: (values) => (values.length ? values.join(',') : null),
  };
}

/**
 * Comma-separated values that may contain commas themselves (e.g. organization names such as "Acme, Inc."): each is
 * percent-encoded, so `organization=Acme%2C%20Inc.,Beta`. Duplicates and empty items are dropped; no values is the
 * default.
 */
export function encodedListParam(): UrlParam<readonly string[]> {
  const decode = (part: string) => {
    try {
      return decodeURIComponent(part);
    } catch {
      return part;
    }
  };
  return {
    parse: (raw) => [...new Set((raw ?? '').split(',').filter(Boolean).map(decode))],
    serialize: (values) => (values.length ? values.map(encodeURIComponent).join(',') : null),
  };
}

/** One of `values`, else `defaultValue`. */
export function choiceParam<T extends string>(values: readonly T[], defaultValue: T): UrlParam<T> {
  return {
    parse: (raw) => (values.includes(raw as T) ? (raw as T) : defaultValue),
    serialize: (value) => (value === defaultValue ? null : value),
  };
}

/** A sort as the URL and the API write it: `field.asc` or `field.desc`. */
export function formatSort(sort: UrlSort): string {
  return `${sort.id}.${sort.desc ? 'desc' : 'asc'}`;
}

/** `sort=field.asc|desc` on one of `fields`, else `defaultSort`. */
export function sortParam<F extends string>(
  fields: readonly F[],
  defaultSort: UrlSort<F>,
): UrlParam<UrlSort<F>> {
  const format = formatSort;
  return {
    parse: (raw) => {
      const [id, dir, ...rest] = (raw ?? '').split('.');
      return fields.includes(id as F) && (dir === 'asc' || dir === 'desc') && !rest.length
        ? { id: id as F, desc: dir === 'desc' }
        : defaultSort;
    },
    serialize: (value) => (format(value) === format(defaultSort) ? null : format(value)),
  };
}

/** The 1-based page number (`page=3`); anything but a whole number of at least 1 is page 1. */
export function pageParam(): UrlParam<number> {
  return {
    parse: (raw) => {
      const n = Number(raw);
      return raw && Number.isInteger(n) && n >= 1 ? n : 1;
    },
    serialize: (value) => (value > 1 ? String(value) : null),
    isPage: true,
  };
}

/** The parameters of one page: a codec per query parameter, giving the value type `V[K]`. */
export type UrlStateSchema<V> = { readonly [K in keyof V]: UrlParam<V[K]> };

/** Options for one change of the URL state. */
export interface UrlStateSetOptions {
  /**
   * Replace the current history entry even when only the page changes (e.g. correcting a page past the end).
   * Changes to anything but the page always replace it.
   */
  readonly replaceUrl?: boolean;
}

export type UrlState<V> = { readonly [K in keyof V]: Signal<V[K]> } & {
  /**
   * Writes `patch` to the URL, keeping other query parameters. Default values are left out. Any change but the page
   * resets the page to 1 and replaces the history entry; a change of only the page adds one, so Back steps through
   * the pages.
   */
  readonly set: (patch: Partial<V>, options?: UrlStateSetOptions) => void;
};

/**
 * Keeps a list page's sort, filters, search and page in the URL's query parameters, so Back, a reload and a shared
 * link restore them. Each page declares its parameters once; the result has one signal per parameter (parsed, with
 * invalid values falling back to the defaults) and `set` to change them. Call in an injection context of a routed
 * component (or a component inside one): tabs are separate routes, so their parameters never clash.
 *
 * ```ts
 * readonly state = injectUrlState({
 *   q: textParam(),
 *   connector: listParam(CONNECTORS),
 *   sort: sortParam(['name', 'lastRun'], { id: 'name', desc: false }),
 *   page: pageParam(),
 * });
 * ```
 */
export function injectUrlState<V extends object>(schema: UrlStateSchema<V>): UrlState<V> {
  const router = inject(Router);
  const route = inject(ActivatedRoute);
  const params = toSignal(route.queryParamMap, { initialValue: route.snapshot.queryParamMap });
  const keys = Object.keys(schema) as (keyof V & string)[];

  const state: Record<string, unknown> = {};
  for (const key of keys) {
    const param = schema[key];
    // Equal when written the same in the URL: a change of another parameter (a new ParamMap, new arrays) does not
    // notify, so lists do not reload for it.
    state[key] = computed(() => param.parse(params().get(key)), {
      equal: (a, b) => param.serialize(a) === param.serialize(b),
    });
  }

  state['set'] = (patch: Partial<V>, options: UrlStateSetOptions = {}) => {
    const changed = (Object.keys(patch) as (keyof V & string)[]).filter((k) => k in schema);
    const onlyPage = changed.every((k) => schema[k].isPage);
    const queryParams: Record<string, string | null> = {};
    if (!onlyPage) {
      for (const key of keys) {
        if (schema[key].isPage) {
          queryParams[key] = null;
        }
      }
    }
    for (const key of changed) {
      queryParams[key] = schema[key].serialize(patch[key] as V[typeof key]);
    }
    void router.navigate([], {
      relativeTo: route,
      queryParams,
      queryParamsHandling: 'merge',
      replaceUrl: !onlyPage || !!options.replaceUrl,
    });
  };

  return state as UrlState<V>;
}

/** A table's sorting (TanStack Table's `SortingState`) for a URL sort. */
export function toSorting(sort: UrlSort): { id: string; desc: boolean }[] {
  return [{ id: sort.id, desc: sort.desc }];
}

/** The URL sort for a table's sorting: its first column, else (sorting removed, or an unknown column) the default. */
export function fromSorting<F extends string>(
  sorting: readonly { id: string; desc: boolean }[],
  fields: readonly F[],
  defaultSort: UrlSort<F>,
): UrlSort<F> {
  const s = sorting[0];
  return s && fields.includes(s.id as F) ? { id: s.id as F, desc: s.desc } : defaultSort;
}
