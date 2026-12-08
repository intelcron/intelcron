import { computed, inject, signal } from '@angular/core';
import { type ApiError, type Connector, ConnectorsApi } from '../../data-access/connectors-api';
import {
  TEST_SEARCH_CONNECTORS,
  TestSearchApi,
  type TestSearchResult,
} from '../../data-access/test-search-api';

export type TestSearchStatus = 'idle' | 'running' | 'done' | 'error';

/** A Test search result with what the view needs about its Connector. */
export interface TestSearchView extends TestSearchResult {
  connectorName: string;
  quotaUnit: Connector['quotaUnit'];
}

/** Why a Test search cannot run on a Connector now, with a link to fix it when there is one. */
export interface TestSearchBlocker {
  text: string;
  connectorsLink: boolean;
}

/** "1 query credit" / "3 searches" in a Connector's quota unit. */
export function formatQuota(amount: number, unit: Connector['quotaUnit']): string {
  return `${amount.toLocaleString()} ${amount === 1 ? unit.singular : unit.plural}`;
}

/**
 * Test search state shared by Home and Create Query (create it in a component's field initializer): the
 * Connectors from the API, whether one can be searched, the estimate, and running a search.
 */
export class TestSearchState {
  private readonly connectorsApi = inject(ConnectorsApi);
  private readonly api = inject(TestSearchApi);

  readonly status = signal<TestSearchStatus>('idle');
  readonly result = signal<TestSearchView | null>(null);
  readonly error = signal<string | null>(null);

  private readonly connectors = computed(() =>
    this.connectorsApi.catalog.hasValue() ? (this.connectorsApi.catalog.value()?.items ?? []) : [],
  );

  connector(id: Connector['id']): Connector | undefined {
    return this.connectors().find((c) => c.id === id);
  }

  /** Why a Test search on id cannot run now; null when it can (or while the Connectors load). */
  blocker(id: Connector['id']): TestSearchBlocker | null {
    const c = this.connector(id);
    if (!c) {
      return null;
    }
    if (!c.enabled) {
      return {
        text: `${c.name} is disabled, so Test searches are blocked. Enable it on`,
        connectorsLink: true,
      };
    }
    if (!TEST_SEARCH_CONNECTORS.includes(id)) {
      return { text: `Test search on ${c.name} is not available yet.`, connectorsLink: false };
    }
    if (c.organizationKey.source === 'none' && !c.personalKey.set) {
      return { text: `${c.name} has no API key yet. Set one on`, connectorsLink: true };
    }
    return null;
  }

  /** Whether a Test search on id can run now (Connectors loaded, nothing blocking, not already running). */
  canRun(id: Connector['id']): boolean {
    return !!this.connector(id) && !this.blocker(id) && this.status() !== 'running';
  }

  /** The estimated cost of one Test search, e.g. "1 query credit". */
  estimate(id: Connector['id']): string {
    const c = this.connector(id);
    return c ? formatQuota(1, c.quotaUnit) : '…';
  }

  async run(id: Connector['id'], query: string): Promise<void> {
    const c = this.connector(id);
    if (!c) {
      return;
    }
    this.status.set('running');
    this.error.set(null);
    try {
      const result = await this.api.run(id, query.trim());
      this.result.set({ ...result, connectorName: c.name, quotaUnit: c.quotaUnit });
      this.status.set('done');
    } catch (e) {
      this.result.set(null);
      this.error.set((e as ApiError).message ?? 'Test search failed.');
      this.status.set('error');
    }
  }

  reset(): void {
    this.status.set('idle');
    this.result.set(null);
    this.error.set(null);
  }
}
