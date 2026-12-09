import { HttpClient } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { catchError, firstValueFrom, map, throwError } from 'rxjs';
import { ApiConfiguration } from '../api/generated/api-configuration';
import { runTestSearch } from '../api/generated/fn/collection/run-test-search';
import type { Connector } from '../api/generated/models/connector';
import type { TestSearchResult } from '../api/generated/models/test-search-result';
import { toApiError } from './api-error';

export type { TestSearchResult };

/** Connectors IntelCron can Test search so far (the API answers 409 for the others). */
export const TEST_SEARCH_CONNECTORS: readonly Connector['id'][] = ['shodan', 'urlscan', 'censys', 'virustotal'];

/**
 * Data access for Test search (ADR-0009): one call per search, each with a fresh Idempotency-Key, so a
 * retried request never spends quota twice. Rejects with ApiError (the server's message, e.g. how long to
 * wait after a 429).
 */
@Injectable({ providedIn: 'root' })
export class TestSearchApi {
  private readonly http = inject(HttpClient);
  private readonly config = inject(ApiConfiguration);

  run(connectorId: Connector['id'], query: string): Promise<TestSearchResult> {
    return firstValueFrom(
      runTestSearch(this.http, this.config.rootUrl, {
        connectorId,
        'Idempotency-Key': crypto.randomUUID(),
        body: { query },
      }).pipe(
        map((r) => r.body),
        catchError((e: unknown) => throwError(() => toApiError(e))),
      ),
    );
  }
}
