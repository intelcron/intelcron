import { HttpClient } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { catchError, firstValueFrom, map, type Observable, throwError } from 'rxjs';
import { ApiConfiguration } from '../api/generated/api-configuration';
import { checkApiKey } from '../api/generated/fn/collection/check-api-key';
import { listConnectors } from '../api/generated/fn/collection/list-connectors';
import { removeOrganizationApiKey } from '../api/generated/fn/collection/remove-organization-api-key';
import { removePersonalApiKey } from '../api/generated/fn/collection/remove-personal-api-key';
import { setOrganizationApiKey } from '../api/generated/fn/collection/set-organization-api-key';
import { setPersonalApiKey } from '../api/generated/fn/collection/set-personal-api-key';
import { updateConnector } from '../api/generated/fn/collection/update-connector';
import type { Connector } from '../api/generated/models/connector';
import type { ConnectorList } from '../api/generated/models/connector-list';
import type { KeyCheck } from '../api/generated/models/key-check';
import { type ApiError, toApiError } from './api-error';

export type { ApiError, Connector, ConnectorList, KeyCheck };

/**
 * Connectors whose keys IntelCron can check (Shodan, urlscan and VirusTotal show their quota; Censys its credits).
 */
export const KEY_CHECK_CONNECTORS: readonly Connector['id'][] = [
  'shodan',
  'urlscan',
  'censys',
  'virustotal',
];

/**
 * Data access for Connectors (ADR-0009, ADR-0010): the catalog with the Organization's state as a shared
 * resource, and the changes as promises that reject with ApiError. After a change the resource holds the
 * Connector the server returned, so every page sees it.
 */
@Injectable({ providedIn: 'root' })
export class ConnectorsApi {
  private readonly http = inject(HttpClient);
  private readonly config = inject(ApiConfiguration);

  /** GET /api/v1/connectors, loaded once and shared; `reload()` retries. */
  readonly catalog = rxResource<ConnectorList, undefined>({
    stream: () =>
      listConnectors(this.http, this.config.rootUrl).pipe(map((response) => response.body)),
  });

  /** Enables or disables a Connector for the Organization (Admins). */
  setEnabled(connectorId: Connector['id'], enabled: boolean): Promise<Connector> {
    return this.apply(
      updateConnector(this.http, this.config.rootUrl, { connectorId, body: { enabled } }),
    );
  }

  /** Stores the Organization key, encrypted (Admins); 409 when it comes from an environment variable. */
  setOrganizationKey(connectorId: Connector['id'], apiKey: string): Promise<Connector> {
    return this.apply(
      setOrganizationApiKey(this.http, this.config.rootUrl, { connectorId, body: { apiKey } }),
    );
  }

  removeOrganizationKey(connectorId: Connector['id']): Promise<Connector> {
    return this.apply(removeOrganizationApiKey(this.http, this.config.rootUrl, { connectorId }));
  }

  /** Stores your own key (Analysts and Admins); your searches use it instead of the Organization key. */
  setPersonalKey(connectorId: Connector['id'], apiKey: string): Promise<Connector> {
    return this.apply(
      setPersonalApiKey(this.http, this.config.rootUrl, { connectorId, body: { apiKey } }),
    );
  }

  removePersonalKey(connectorId: Connector['id']): Promise<Connector> {
    return this.apply(removePersonalApiKey(this.http, this.config.rootUrl, { connectorId }));
  }

  /**
   * Asks the platform about the key your searches would use (your own, else the Organization key), without
   * spending quota; resolves with its plan and usage, or rejects with ApiError (409, 502).
   */
  checkKey(connectorId: Connector['id']): Promise<KeyCheck> {
    return firstValueFrom(
      checkApiKey(this.http, this.config.rootUrl, { connectorId }).pipe(
        map((r) => r.body),
        catchError((e: unknown) => throwError(() => toApiError(e))),
      ),
    );
  }

  private async apply(request: Observable<{ body: Connector }>): Promise<Connector> {
    const updated = await firstValueFrom(
      request.pipe(
        map((r) => r.body),
        catchError((e: unknown) => throwError(() => toApiError(e))),
      ),
    );
    if (this.catalog.hasValue()) {
      this.catalog.update(
        (list) =>
          list && { ...list, items: list.items.map((c) => (c.id === updated.id ? updated : c)) },
      );
    }
    return updated;
  }
}
