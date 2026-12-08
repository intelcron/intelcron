import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmDialogImports } from '@spartan-ng/helm/dialog';
import { AuthService } from '../../data-access/auth';
import {
  type ApiError,
  type Connector,
  ConnectorsApi,
  KEY_CHECK_CONNECTORS,
  type KeyCheck,
} from '../../data-access/connectors-api';
import { connectorInfo, quotaReset } from '../../mock/connectors';
import type { ConnectorId } from '../../mock/query-tree';
import { ApiKeyDialog } from './api-key-dialog';
import { type ConnectorCardModel, ConnectorCard } from './connector-card';

/** A key removal awaiting confirmation. */
interface PendingRemoval {
  connector: Connector;
  personal: boolean;
}

/**
 * Connectors: one card per platform with enabled switch, quota usage, last use, Queries, API keys and links
 * (ADR-0010). Admins enable/disable Connectors (disabling asks first: its Queries stop running) and manage the
 * Organization key; Analysts and Admins manage their own key; Viewers only read.
 *
 * Data: catalog, enabled state and key state come from the API; quota usage from a key check, run for each
 * Connector the user may check when the page opens.
 */
@Component({
  selector: 'app-connectors-page',
  imports: [HlmButtonImports, HlmDialogImports, ConnectorCard, ApiKeyDialog],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="mx-auto max-w-6xl space-y-4">
      @if (catalog.error()) {
        <div
          role="alert"
          class="border-destructive/40 text-destructive flex flex-wrap items-center gap-3 rounded-md border px-4 py-3 text-sm"
        >
          <span>Could not load the Connectors. Check that the IntelCron server is running.</span>
          <button hlmBtn variant="outline" size="sm" type="button" (click)="catalog.reload()">
            Try again
          </button>
        </div>
      } @else if (catalog.isLoading() && !cards().length) {
        <p class="text-muted-foreground text-sm" role="status">Loading Connectors…</p>
      } @else {
        <p class="text-muted-foreground text-sm">
          {{ enabledCount() }} of {{ cards().length }} Connectors enabled. Quota usage is per
          Connector, in that platform's unit.
        </p>
      }
      @if (actionError(); as message) {
        <p role="alert" class="text-destructive text-sm">{{ message }}</p>
      }
      <div class="grid gap-6 md:grid-cols-2">
        @for (card of cards(); track card.info.id) {
          <app-connector-card
            [model]="card"
            [switchOn]="card.enabled && pendingDisable() !== card.info.id"
            [canManage]="isAdmin()"
            [canSetPersonal]="canSetPersonal()"
            [keyStorage]="keyStorage()"
            (enabledChange)="toggle(card.info.id, $event)"
            (setOrgKey)="openKeyDialog(card.info.id, false)"
            (removeOrgKey)="askRemove(card.info.id, false)"
            (setMyKey)="openKeyDialog(card.info.id, true)"
            (removeMyKey)="askRemove(card.info.id, true)"
            (checkKey)="checkKey(card.info.id)"
          />
        }
      </div>
    </div>

    <hlm-dialog [state]="pending() ? 'open' : 'closed'" (closed)="pendingDisable.set(null)">
      <hlm-dialog-content *hlmDialogPortal class="sm:max-w-md">
        <hlm-dialog-header>
          <h3 hlmDialogTitle>Disable {{ pending()?.info?.name }}?</h3>
          <p hlmDialogDescription>
            {{ pending()?.activeQueries }} active
            {{ pending()?.activeQueries === 1 ? 'Query' : 'Queries' }} will stop running until you
            enable it again, and Test searches on {{ pending()?.info?.name }} are blocked. No quota
            is used while disabled. API keys stay.
          </p>
        </hlm-dialog-header>
        <hlm-dialog-footer>
          <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
          <button hlmBtn variant="destructive" type="button" (click)="confirmDisable()">
            Disable
          </button>
        </hlm-dialog-footer>
      </hlm-dialog-content>
    </hlm-dialog>

    <hlm-dialog [state]="pendingRemoval() ? 'open' : 'closed'" (closed)="pendingRemoval.set(null)">
      <hlm-dialog-content *hlmDialogPortal class="sm:max-w-md">
        @if (pendingRemoval(); as r) {
          <hlm-dialog-header>
            <h3 hlmDialogTitle>
              Remove {{ r.personal ? 'your' : 'the Organization' }} {{ r.connector.name }} API key?
            </h3>
            <p hlmDialogDescription>
              @if (r.personal) {
                Your searches on {{ r.connector.name }} then use the Organization key.
              } @else {
                Runs and Test searches on {{ r.connector.name }} then need a personal key, or stop
                until a new key is set.
              }
            </p>
          </hlm-dialog-header>
          <hlm-dialog-footer>
            <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
            <button hlmBtn variant="destructive" type="button" (click)="confirmRemove(r)">
              Remove key
            </button>
          </hlm-dialog-footer>
        }
      </hlm-dialog-content>
    </hlm-dialog>

    <app-api-key-dialog (save)="saveKey($event)" />
  `,
})
export class ConnectorsPage {
  private readonly api = inject(ConnectorsApi);
  private readonly auth = inject(AuthService);
  private readonly keyDialog = viewChild.required(ApiKeyDialog);

  protected readonly catalog = this.api.catalog;
  protected readonly pendingDisable = signal<ConnectorId | null>(null);
  protected readonly pendingRemoval = signal<PendingRemoval | null>(null);
  /** The key being entered in the dialog. */
  private readonly keyTarget = signal<{ id: ConnectorId; personal: boolean } | null>(null);
  protected readonly actionError = signal('');
  /** Key checks done on this page, per Connector. */
  private readonly checks = signal<
    Partial<Record<ConnectorId, { busy: boolean; result?: KeyCheck; error?: string }>>
  >({});

  protected readonly isAdmin = computed(() => this.auth.user()?.role === 'admin');
  protected readonly canSetPersonal = computed(() => this.auth.user()?.role !== 'viewer');
  private readonly connectors = computed(() =>
    this.catalog.hasValue() ? this.catalog.value().items : [],
  );
  protected readonly keyStorage = computed(() =>
    this.catalog.hasValue() ? this.catalog.value().keyStorage : false,
  );

  protected readonly cards = computed<ConnectorCardModel[]>(() =>
    this.connectors().map((connector) => {
      const id = connector.id;
      const unit = connector.quotaUnit;
      return {
        info: {
          ...connectorInfo(id),
          name: connector.name,
          description: connector.description,
          website: connector.website,
          statusUrl: connector.statusUrl,
        },
        organizationKey: connector.organizationKey,
        personalKey: connector.personalKey,
        canCheck:
          this.canSetPersonal() &&
          connector.enabled &&
          KEY_CHECK_CONNECTORS.includes(id) &&
          (connector.personalKey.set || connector.organizationKey.source !== 'none'),
        check: this.checks()[id],
        unit,
        resetText: quotaReset(unit),
        enabled: connector.enabled,
        queries: connector.queries.total,
        activeQueries: connector.queries.active,
        lastUsed: connector.lastUsedAt ? new Date(connector.lastUsedAt) : undefined,
      };
    }),
  );

  constructor() {
    // The shared catalog is loaded once per session; Query counts and last use change, so fetch it again on every
    // visit (the previous list stays visible meanwhile). On the first visit it is loading already.
    if (!this.catalog.isLoading()) {
      this.catalog.reload();
    }
    // The quota comes from the platform: check each key once when the page opens (a check spends no quota).
    effect(() => {
      const due = this.cards().filter((c) => c.canCheck && !untracked(this.checks)[c.info.id]);
      for (const c of due) {
        void this.checkKey(c.info.id);
      }
    });
  }

  protected readonly enabledCount = computed(() => this.cards().filter((c) => c.enabled).length);
  protected readonly pending = computed(() =>
    this.cards().find((c) => c.info.id === this.pendingDisable()),
  );

  protected toggle(id: ConnectorId, enabled: boolean): void {
    if (enabled) {
      void this.run(() => this.api.setEnabled(id, true));
    } else {
      this.pendingDisable.set(id);
    }
  }

  protected async confirmDisable(): Promise<void> {
    const id = this.pendingDisable();
    this.pendingDisable.set(null);
    if (id) {
      await this.run(() => this.api.setEnabled(id, false));
    }
  }

  protected openKeyDialog(id: ConnectorId, personal: boolean): void {
    const connector = this.connectors().find((c) => c.id === id);
    if (!connector) {
      return;
    }
    this.keyTarget.set({ id, personal });
    this.keyDialog().open({
      connectorName: connector.name,
      personal,
      replacing: personal
        ? connector.personalKey.set
        : connector.organizationKey.source === 'stored',
    });
  }

  protected async saveKey(apiKey: string): Promise<void> {
    const target = this.keyTarget();
    if (!target) {
      return;
    }
    try {
      await (target.personal
        ? this.api.setPersonalKey(target.id, apiKey)
        : this.api.setOrganizationKey(target.id, apiKey));
      this.keyDialog().close();
      this.actionError.set('');
    } catch (e) {
      this.keyDialog().fail(e as ApiError);
    }
  }

  protected async checkKey(id: ConnectorId): Promise<void> {
    this.checks.update((all) => ({ ...all, [id]: { busy: true } }));
    try {
      const result = await this.api.checkKey(id);
      this.checks.update((all) => ({ ...all, [id]: { busy: false, result } }));
    } catch (e) {
      this.checks.update((all) => ({
        ...all,
        [id]: { busy: false, error: (e as ApiError).message },
      }));
    }
  }

  protected askRemove(id: ConnectorId, personal: boolean): void {
    const connector = this.connectors().find((c) => c.id === id);
    if (connector) {
      this.pendingRemoval.set({ connector, personal });
    }
  }

  protected async confirmRemove(r: PendingRemoval): Promise<void> {
    this.pendingRemoval.set(null);
    await this.run(() =>
      r.personal
        ? this.api.removePersonalKey(r.connector.id)
        : this.api.removeOrganizationKey(r.connector.id),
    );
  }

  private async run(action: () => Promise<unknown>): Promise<void> {
    try {
      await action();
      this.actionError.set('');
    } catch (e) {
      this.actionError.set((e as ApiError).message);
    }
  }
}
