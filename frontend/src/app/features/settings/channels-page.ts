import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideBell, lucidePencil, lucidePlus, lucideSend, lucideTrash2 } from '@ng-icons/lucide';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { HlmTableImports } from '@spartan-ng/helm/table';
import { rxResource } from '@angular/core/rxjs-interop';
import {
  type ApiError,
  type Channel,
  type ChannelIntegrations,
  ChannelsApi,
  type IntegrationKind,
} from '../../data-access/channels-api';
import { CHANNEL_KIND_LABELS } from '../../mock/alert-rules';
import { timeAgo } from '../queries/format';
import { QueryEmptyState } from '../queries/query-empty-state';
import { ChannelDialog, type ChannelRequest } from './channel-dialog';
import { ChannelIntegrationsCard } from './channel-integrations-card';
import { IntegrationTokenDialog, type TokenRequest } from './integration-token-dialog';
import { DeleteChannelDialog } from './delete-channel-dialog';
import { SettingsTabs } from './settings-tabs';

/**
 * Settings → Channels (Admins only): the Organization's named notification destinations (email address, Slack
 * channel, Mattermost channel id) that Alert rules send to (docs/PRODUCT.md: Channel). Add, edit, test and
 * delete; a Channel in use cannot be deleted. Below, how each kind sends (ADR-0014): the mail server and the Slack
 * and Mattermost bot tokens.
 */
@Component({
  selector: 'app-channels-page',
  imports: [
    NgIcon,
    HlmBadgeImports,
    HlmButtonImports,
    HlmCardImports,
    HlmTableImports,
    QueryEmptyState,
    SettingsTabs,
    ChannelDialog,
    DeleteChannelDialog,
    ChannelIntegrationsCard,
    IntegrationTokenDialog,
  ],
  providers: [provideIcons({ lucideBell, lucidePencil, lucidePlus, lucideSend, lucideTrash2 })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <app-settings-tabs class="mb-6" />
    <section hlmCard aria-labelledby="channels-title">
      <div hlmCardHeader>
        <h2 hlmCardTitle id="channels-title">Channels</h2>
        <p hlmCardDescription>
          Where Alert rules send their Alerts. Every Query's rules pick one of these.
        </p>
        <div hlmCardAction>
          <button hlmBtn size="sm" type="button" (click)="channelDialog().open()">
            <ng-icon name="lucidePlus" aria-hidden="true" />
            Add Channel
          </button>
        </div>
      </div>
      <div hlmCardContent class="space-y-4">
        @if (notice(); as message) {
          <p role="status" class="bg-muted/60 rounded-md border px-3 py-2 text-sm">
            {{ message }}
          </p>
        }
        @if (failure(); as message) {
          <p
            role="alert"
            class="border-destructive/40 text-destructive rounded-md border px-3 py-2 text-sm"
          >
            {{ message }}
          </p>
        }
        @if (api.list.error()) {
          <div role="alert" class="space-y-2 rounded-md border border-dashed p-4 text-sm">
            <p>The Channels could not be loaded.</p>
            <button hlmBtn variant="outline" size="sm" type="button" (click)="api.list.reload()">
              Try again
            </button>
          </div>
        } @else if (!channels()) {
          <p class="text-muted-foreground text-sm" aria-live="polite">Loading Channels…</p>
        } @else if (!channels()?.length) {
          <app-query-empty-state icon="lucideBell" title="No Channels yet">
            Add an email address, a Slack channel or a Mattermost channel, so Alert rules have
            somewhere to send to.
          </app-query-empty-state>
        } @else {
          <div hlmTableContainer>
            <table hlmTable>
              <caption class="sr-only">
                Channels
              </caption>
              <thead hlmTHead>
                <tr hlmTr>
                  <th hlmTh scope="col">Name</th>
                  <th hlmTh scope="col">Kind</th>
                  <th hlmTh scope="col">Destination</th>
                  <th hlmTh scope="col">Last delivery</th>
                  <th hlmTh scope="col"><span class="sr-only">Actions</span></th>
                </tr>
              </thead>
              <tbody hlmTBody>
                @for (c of channels(); track c.id) {
                  <tr hlmTr>
                    <td hlmTd class="font-medium">{{ c.name }}</td>
                    <td hlmTd>
                      <span hlmBadge variant="secondary">{{ kindLabels[c.kind] }}</span>
                    </td>
                    <td hlmTd class="max-w-80 truncate" [class.font-mono]="c.kind !== 'email'">
                      {{ c.target }}
                    </td>
                    <td hlmTd class="max-w-72 text-sm">
                      @if (delivery(c); as d) {
                        <span
                          class="block truncate"
                          [class.text-destructive]="d.failed"
                          [attr.title]="d.text"
                          >{{ d.text }}</span
                        >
                      } @else {
                        <span class="text-muted-foreground">Nothing sent yet</span>
                      }
                    </td>
                    <td hlmTd class="text-right whitespace-nowrap">
                      <button
                        hlmBtn
                        variant="ghost"
                        size="sm"
                        type="button"
                        [disabled]="testing() === c.id"
                        [attr.aria-label]="'Send a test message to ' + c.name"
                        (click)="test(c)"
                      >
                        <ng-icon name="lucideSend" aria-hidden="true" />
                        {{ testing() === c.id ? 'Sending…' : 'Test' }}
                      </button>
                      <button
                        hlmBtn
                        variant="ghost"
                        size="icon"
                        type="button"
                        [attr.aria-label]="'Edit ' + c.name"
                        (click)="channelDialog().open(c)"
                      >
                        <ng-icon name="lucidePencil" aria-hidden="true" />
                      </button>
                      <button
                        hlmBtn
                        variant="ghost"
                        size="icon"
                        type="button"
                        class="text-destructive"
                        [attr.aria-label]="'Delete ' + c.name"
                        (click)="deleteDialog().open(c)"
                      >
                        <ng-icon name="lucideTrash2" aria-hidden="true" />
                      </button>
                    </td>
                  </tr>
                }
              </tbody>
            </table>
          </div>
        }
      </div>
    </section>

    <app-channel-integrations-card
      class="mt-6 block"
      [state]="integrations()"
      (setToken)="openToken($event)"
      (removeToken)="removeToken($event)"
    />

    <app-channel-dialog (save)="save($event)" />
    <app-delete-channel-dialog (confirm)="remove($event)" />
    <app-integration-token-dialog (save)="saveToken($event)" />
  `,
})
export class ChannelsPage {
  protected readonly api = inject(ChannelsApi);
  protected readonly channelDialog = viewChild.required(ChannelDialog);
  protected readonly deleteDialog = viewChild.required(DeleteChannelDialog);

  protected readonly kindLabels = CHANNEL_KIND_LABELS;
  protected readonly notice = signal('');
  protected readonly channels = computed(() =>
    this.api.list.hasValue() ? this.api.list.value() : undefined,
  );

  protected readonly tokenDialog = viewChild.required(IntegrationTokenDialog);
  protected readonly failure = signal('');
  /** The Channel a test message is being sent to. */
  protected readonly testing = signal<string | null>(null);

  private readonly integrationsRes = rxResource({ stream: () => this.api.integrations() });
  /** Changed state from a set or remove, shown until the next load. */
  private readonly changedIntegrations = signal<ChannelIntegrations | undefined>(undefined);
  protected readonly integrations = computed(
    () =>
      this.changedIntegrations() ??
      (this.integrationsRes.hasValue() ? this.integrationsRes.value() : undefined),
  );

  /** The last delivery in a line: "Sent 5 minutes ago", "Retrying: …", "Failed: …". */
  protected delivery(c: Channel): { text: string; failed: boolean } | null {
    const d = c.lastDelivery;
    if (!d) {
      return null;
    }
    const ago = timeAgo(new Date(d.at), new Date());
    switch (d.status) {
      case 'sent':
        return { text: `Sent ${ago}`, failed: false };
      case 'failed':
        return { text: `Failed ${ago}: ${d.error ?? 'unknown reason'}`, failed: true };
      default:
        return d.error
          ? { text: `Retrying: ${d.error}`, failed: false }
          : { text: 'Queued', failed: false };
    }
  }

  protected async test(channel: Channel): Promise<void> {
    this.testing.set(channel.id);
    this.notice.set('');
    this.failure.set('');
    try {
      await this.api.test(channel.id);
      this.notice.set(`Test message sent to ${channel.name}. Check that it arrived.`);
    } catch (e) {
      this.failure.set(`Test message to ${channel.name} failed: ${(e as ApiError).message}`);
    } finally {
      this.testing.set(null);
    }
  }

  protected openToken(kind: IntegrationKind): void {
    this.tokenDialog().open(kind, this.integrations()?.mattermost.serverUrl ?? '');
  }

  protected async saveToken(request: TokenRequest): Promise<void> {
    try {
      this.changedIntegrations.set(
        await this.api.setIntegration(request.kind, request.token, request.serverUrl),
      );
      this.tokenDialog().close();
      this.notice.set(`The ${label(request.kind)} bot token is saved.`);
    } catch (e) {
      this.tokenDialog().fail(e as ApiError);
    }
  }

  protected async removeToken(kind: IntegrationKind): Promise<void> {
    this.failure.set('');
    try {
      this.changedIntegrations.set(await this.api.removeIntegration(kind));
      this.notice.set(`The ${label(kind)} bot token is removed.`);
    } catch (e) {
      this.failure.set((e as ApiError).message);
    }
  }

  protected async save(request: ChannelRequest): Promise<void> {
    const { id, ...fields } = request;
    try {
      const saved = id ? await this.api.update(id, fields) : await this.api.create(fields);
      this.channelDialog().close();
      this.notice.set(id ? `${saved.name} is changed.` : `${saved.name} is added.`);
    } catch (e) {
      this.channelDialog().fail(e as ApiError);
    }
  }

  protected async remove(channel: Channel): Promise<void> {
    try {
      await this.api.remove(channel.id);
      this.deleteDialog().close();
      this.notice.set(`${channel.name} is deleted.`);
    } catch (e) {
      this.deleteDialog().fail(e as ApiError);
    }
  }
}

const label = (kind: IntegrationKind) => (kind === 'slack' ? 'Slack' : 'Mattermost');
