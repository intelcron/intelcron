import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import type {
  ChannelIntegrations,
  IntegrationKind,
  TokenIntegration,
} from '../../data-access/channels-api';

interface Row {
  kind: 'email' | IntegrationKind;
  label: string;
  state: string;
  detail: string;
  ready: boolean;
  /** Set token, Replace, Remove: only for a token that is not from an environment variable. */
  canSet: boolean;
  canRemove: boolean;
}

/**
 * How each Channel kind sends (ADR-0014): email through the instance's mail server (environment variables only),
 * Slack and Mattermost with the Organization's bot token (an environment variable, or set here; shown as its last
 * 4 characters). Presentational: state in, set and remove requests out.
 */
@Component({
  selector: 'app-channel-integrations-card',
  imports: [HlmBadgeImports, HlmButtonImports, HlmCardImports],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section hlmCard aria-labelledby="integrations-title">
      <div hlmCardHeader>
        <h2 hlmCardTitle id="integrations-title">How Channels send</h2>
        <p hlmCardDescription>
          Each kind of Channel needs a way to send. Use Test on a Channel to check it.
        </p>
      </div>
      <div hlmCardContent>
        @if (!state()) {
          <p class="text-muted-foreground text-sm" aria-live="polite">Loading…</p>
        } @else {
          <ul class="divide-y rounded-md border">
            @for (r of rows(); track r.kind) {
              <li class="flex flex-col gap-2 px-3 py-3 sm:flex-row sm:items-center sm:gap-4">
                <div class="min-w-0 flex-1 space-y-1">
                  <div class="flex flex-wrap items-center gap-2">
                    <span class="text-sm font-medium">{{ r.label }}</span>
                    <span
                      hlmBadge
                      [variant]="r.ready ? 'secondary' : 'outline'"
                      [class.text-warning]="!r.ready"
                      >{{ r.state }}</span
                    >
                  </div>
                  <p class="text-muted-foreground text-xs break-words">{{ r.detail }}</p>
                </div>
                @if (r.canSet) {
                  <div class="flex shrink-0 gap-2">
                    <button
                      hlmBtn
                      variant="outline"
                      size="sm"
                      type="button"
                      [attr.aria-label]="
                        (r.canRemove ? 'Replace the ' : 'Set the ') + r.label + ' token'
                      "
                      (click)="setToken.emit(asIntegration(r.kind))"
                    >
                      {{ r.canRemove ? 'Replace token' : 'Set token' }}
                    </button>
                    @if (r.canRemove) {
                      <button
                        hlmBtn
                        variant="ghost"
                        size="sm"
                        type="button"
                        class="text-destructive"
                        [attr.aria-label]="'Remove the ' + r.label + ' token'"
                        (click)="removeToken.emit(asIntegration(r.kind))"
                      >
                        Remove
                      </button>
                    }
                  </div>
                }
              </li>
            }
          </ul>
          @if (!state()?.tokenStorage) {
            <p class="text-muted-foreground mt-2 text-xs">
              Tokens cannot be entered here until the server has INTELCRON_SECRET_KEY; until then
              they come from environment variables only.
            </p>
          }
        }
      </div>
    </section>
  `,
})
export class ChannelIntegrationsCard {
  readonly state = input<ChannelIntegrations | undefined>();
  readonly setToken = output<IntegrationKind>();
  readonly removeToken = output<IntegrationKind>();

  protected readonly rows = computed<Row[]>(() => {
    const s = this.state();
    if (!s) {
      return [];
    }
    const email: Row = {
      kind: 'email',
      label: 'Email',
      ready: s.email.configured,
      state: s.email.configured ? 'Ready' : 'Not set up',
      detail: s.email.configured
        ? `Sent from ${s.email.from} through the server's mail server.`
        : 'Set INTELCRON_SMTP_HOST, _FROM and, if needed, _USERNAME and _PASSWORD on the server.',
      canSet: false,
      canRemove: false,
    };
    return [
      email,
      this.tokenRow('slack', 'Slack', s.slack, s.tokenStorage),
      this.tokenRow('mattermost', 'Mattermost', s.mattermost, s.tokenStorage),
    ];
  });

  private tokenRow(
    kind: IntegrationKind,
    label: string,
    t: TokenIntegration,
    storage: boolean,
  ): Row {
    const server = t.serverUrl ? ` on ${t.serverUrl}` : '';
    const detail = {
      env: `Bot token ••••${t.last4 ?? ''}${server}, from the environment variable ${t.envVar}.`,
      stored: `Bot token ••••${t.last4 ?? ''}${server}, set here.`,
      none: `No bot token yet. Set one here, or with the environment variable ${t.envVar}.`,
    }[t.source];
    return {
      kind,
      label,
      ready: t.source !== 'none',
      state: t.source === 'none' ? 'Not set up' : 'Ready',
      detail,
      canSet: t.source !== 'env' && storage,
      canRemove: t.source === 'stored',
    };
  }

  protected asIntegration(kind: Row['kind']): IntegrationKind {
    return kind === 'mattermost' ? 'mattermost' : 'slack';
  }
}
