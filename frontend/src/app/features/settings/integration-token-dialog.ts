import {
  ChangeDetectionStrategy,
  Component,
  computed,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmDialog, HlmDialogImports } from '@spartan-ng/helm/dialog';
import { HlmInputImports } from '@spartan-ng/helm/input';
import { HlmLabelImports } from '@spartan-ng/helm/label';
import type { ApiError, IntegrationKind } from '../../data-access/channels-api';

/** What the dialog asks to store. */
export interface TokenRequest {
  kind: IntegrationKind;
  token: string;
  serverUrl?: string;
}

/**
 * Enter the Organization's Slack or Mattermost bot token (and Mattermost's server address). The token is never
 * shown again. `open(kind, serverUrl?)`; emits `save` and stays open until the parent calls `close()` or
 * `fail(error)`. Presentational.
 */
@Component({
  selector: 'app-integration-token-dialog',
  imports: [HlmButtonImports, HlmDialogImports, HlmInputImports, HlmLabelImports],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hlm-dialog>
      <hlm-dialog-content *hlmDialogPortal class="sm:max-w-md">
        <hlm-dialog-header>
          <h3 hlmDialogTitle>{{ title() }}</h3>
          <p hlmDialogDescription>
            @if (kind() === 'slack') {
              A bot token of a Slack app with the chat:write scope (it starts with xoxb-). Invite
              the app to each channel it posts in.
            } @else {
              A bot account's access token on your Mattermost server. Add the bot to each channel it
              posts in.
            }
            It is stored encrypted and never shown again.
          </p>
        </hlm-dialog-header>
        <form class="grid gap-4" novalidate (submit)="$event.preventDefault(); submit()">
          @if (kind() === 'mattermost') {
            <div class="grid gap-2">
              <label hlmLabel for="integration-server">Server address</label>
              <input
                hlmInput
                id="integration-server"
                type="url"
                autocomplete="off"
                placeholder="https://chat.example.org"
                [value]="serverUrl()"
                (input)="serverUrl.set(valueOf($event)); errors.set({})"
                [attr.aria-invalid]="errors()['/serverUrl'] ? 'true' : null"
                [attr.aria-describedby]="errors()['/serverUrl'] ? 'integration-server-error' : null"
              />
              @if (errors()['/serverUrl']; as message) {
                <p id="integration-server-error" class="text-destructive text-sm">{{ message }}</p>
              }
            </div>
          }
          <div class="grid gap-2">
            <label hlmLabel for="integration-token">Bot token</label>
            <input
              hlmInput
              id="integration-token"
              type="password"
              autocomplete="off"
              class="font-mono"
              [placeholder]="kind() === 'slack' ? 'xoxb-…' : ''"
              [value]="token()"
              (input)="token.set(valueOf($event)); errors.set({})"
              [attr.aria-invalid]="errors()['/token'] ? 'true' : null"
              [attr.aria-describedby]="errors()['/token'] ? 'integration-token-error' : null"
            />
            @if (errors()['/token']; as message) {
              <p id="integration-token-error" class="text-destructive text-sm">{{ message }}</p>
            }
          </div>
          @if (errors()['']; as message) {
            <p role="alert" class="text-destructive text-sm">{{ message }}</p>
          }
          <hlm-dialog-footer>
            <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
            <button hlmBtn type="submit" [disabled]="busy()">
              {{ busy() ? 'Saving…' : 'Save token' }}
            </button>
          </hlm-dialog-footer>
        </form>
      </hlm-dialog-content>
    </hlm-dialog>
  `,
})
export class IntegrationTokenDialog {
  private readonly dialog = viewChild.required(HlmDialog);
  readonly save = output<TokenRequest>();

  protected readonly kind = signal<IntegrationKind>('slack');
  protected readonly title = computed(() =>
    this.kind() === 'slack' ? 'Slack bot token' : 'Mattermost server and bot token',
  );
  protected readonly token = signal('');
  protected readonly serverUrl = signal('');
  /** Messages per field pointer ('' for the dialog as a whole). */
  protected readonly errors = signal<Record<string, string>>({});
  protected readonly busy = signal(false);

  open(kind: IntegrationKind, serverUrl = ''): void {
    this.kind.set(kind);
    this.token.set('');
    this.serverUrl.set(serverUrl);
    this.errors.set({});
    this.busy.set(false);
    this.dialog().open();
  }

  close(): void {
    this.busy.set(false);
    this.dialog().close();
  }

  fail(e: ApiError): void {
    this.busy.set(false);
    const field = e.pointer === '/token' || e.pointer === '/serverUrl' ? e.pointer : '';
    this.errors.set({ [field]: e.message });
  }

  protected submit(): void {
    const token = this.token().trim();
    const serverUrl = this.serverUrl().trim();
    const errors: Record<string, string> = {};
    if (!token) {
      errors['/token'] = 'Enter the bot token.';
    }
    if (this.kind() === 'mattermost' && !serverUrl) {
      errors['/serverUrl'] = 'Enter the Mattermost server’s address.';
    }
    this.errors.set(errors);
    if (Object.keys(errors).length) {
      return;
    }
    this.busy.set(true);
    this.save.emit({
      kind: this.kind(),
      token,
      serverUrl: this.kind() === 'mattermost' ? serverUrl : undefined,
    });
  }

  protected valueOf(event: Event): string {
    return (event.target as HTMLInputElement).value;
  }
}
