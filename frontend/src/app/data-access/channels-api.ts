import { HttpClient } from '@angular/common/http';
import { inject, Injectable } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { catchError, firstValueFrom, map, type Observable, throwError } from 'rxjs';
import { ApiConfiguration } from '../api/generated/api-configuration';
import { createChannel } from '../api/generated/fn/alerting/create-channel';
import { deleteChannel } from '../api/generated/fn/alerting/delete-channel';
import { getChannelIntegrations } from '../api/generated/fn/alerting/get-channel-integrations';
import { removeChannelIntegration } from '../api/generated/fn/alerting/remove-channel-integration';
import { setChannelIntegration } from '../api/generated/fn/alerting/set-channel-integration';
import { testChannel } from '../api/generated/fn/alerting/test-channel';
import { listChannels } from '../api/generated/fn/alerting/list-channels';
import { updateChannel } from '../api/generated/fn/alerting/update-channel';
import type { Channel } from '../api/generated/models/channel';
import type { ChannelChange } from '../api/generated/models/channel-change';
import type { ChannelIntegrations } from '../api/generated/models/channel-integrations';
import type { ChannelKind } from '../api/generated/models/channel-kind';
import type { TokenIntegration } from '../api/generated/models/token-integration';
import type { NewChannel } from '../api/generated/models/new-channel';
import { ApiError, toApiError } from './api-error';

export type {
  Channel,
  ChannelChange,
  ChannelIntegrations,
  ChannelKind,
  NewChannel,
  TokenIntegration,
};

/** The Channel kinds that send with the Organization's bot token. */
export type IntegrationKind = 'slack' | 'mattermost';
export { ApiError };

/**
 * Data access for Channels (alerting, ADR-0009): the Organization's Channels as a shared resource (Settings and
 * the Alert rule dialog read it), and Admin changes as promises that reject with ApiError and reload the list.
 * Sending (ADR-0014): how each kind sends (Admins), the Slack and Mattermost bot tokens, and a test message.
 */
@Injectable({ providedIn: 'root' })
export class ChannelsApi {
  private readonly http = inject(HttpClient);
  private readonly config = inject(ApiConfiguration);

  /** GET /api/v1/channels: every Channel, by name. */
  readonly list = rxResource<Channel[], undefined>({
    stream: () => listChannels(this.http, this.config.rootUrl).pipe(map((r) => r.body.items)),
  });

  async create(channel: NewChannel): Promise<Channel> {
    return this.afterChange(
      this.call(createChannel(this.http, this.config.rootUrl, { body: channel })),
    );
  }

  async update(channelId: string, change: ChannelChange): Promise<Channel> {
    return this.afterChange(
      this.call(updateChannel(this.http, this.config.rootUrl, { channelId, body: change })),
    );
  }

  async remove(channelId: string): Promise<void> {
    await this.afterChange(this.call(deleteChannel(this.http, this.config.rootUrl, { channelId })));
  }

  /** GET /api/v1/channel-integrations (Admins). */
  integrations(): Observable<ChannelIntegrations> {
    return getChannelIntegrations(this.http, this.config.rootUrl).pipe(map((r) => r.body));
  }

  /** Stores the Organization's bot token (and Mattermost's server address); rejects with ApiError. */
  setIntegration(
    kind: IntegrationKind,
    token: string,
    serverUrl?: string,
  ): Promise<ChannelIntegrations> {
    return this.call(
      setChannelIntegration(this.http, this.config.rootUrl, {
        kind,
        body: serverUrl === undefined ? { token } : { token, serverUrl },
      }),
    );
  }

  removeIntegration(kind: IntegrationKind): Promise<ChannelIntegrations> {
    return this.call(removeChannelIntegration(this.http, this.config.rootUrl, { kind }));
  }

  /** Sends a test message; rejects with ApiError (409: not set up, 502: the platform's reason). */
  async test(channelId: string): Promise<void> {
    await this.call(testChannel(this.http, this.config.rootUrl, { channelId }));
  }

  private async afterChange<T>(request: Promise<T>): Promise<T> {
    const result = await request;
    this.list.reload();
    return result;
  }

  private call<T>(request: Observable<{ body: T }>): Promise<T> {
    return firstValueFrom(
      request.pipe(
        map((r) => r.body),
        catchError((e: unknown) => throwError(() => toApiError(e))),
      ),
    );
  }
}
