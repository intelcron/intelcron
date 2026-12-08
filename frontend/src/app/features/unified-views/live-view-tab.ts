import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { RouterLink } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideBell, lucideTrash2 } from '@ng-icons/lucide';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { HlmDialogImports } from '@spartan-ng/helm/dialog';
import {
  type ApiError,
  MIN_VIEW_MEMBERS,
  type UnifiedViewMember,
  UnifiedViewsApi,
} from '../../data-access/unified-views-api';
import { OBSERVABLE_TYPE_LABELS, type ObservableType } from '../../mock/query-detail';
import { CONNECTOR_LABELS } from '../../mock/query-tree';
import { QueryEmptyState } from '../queries/query-empty-state';
import { UnifiedViewContext } from './unified-view-context';

export type LiveViewTabName = 'queries' | 'alerts';

/**
 * Parts of a real Unified view's tabs: its member Queries (the Queries tab, and on the Overview), and the Alerts
 * tab's empty state until Alert rules on views (U4) are built. With `editable` (the Queries tab), its author and
 * Admins remove a member after a confirmation that says how many Observables only that Query found; not below 2.
 */
@Component({
  selector: 'app-live-view-tab',
  imports: [
    DatePipe,
    RouterLink,
    NgIcon,
    HlmBadgeImports,
    HlmButtonImports,
    HlmCardImports,
    HlmDialogImports,
    QueryEmptyState,
  ],
  providers: [provideIcons({ lucideBell, lucideTrash2 })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'block' },
  template: `
    @switch (tab()) {
      @case ('queries') {
        <section hlmCard aria-labelledby="view-members-title">
          <div hlmCardHeader>
            <h3 hlmCardTitle id="view-members-title">Queries in this view</h3>
            <p hlmCardDescription>
              Their Observables are combined; Observables a Query found before it joined count as
              already seen.
            </p>
          </div>
          <div hlmCardContent>
            <ul class="divide-y rounded-md border">
              @for (m of members(); track m.id) {
                <li class="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2.5">
                  <span hlmBadge variant="outline">{{ connectorLabels[m.connector] }}</span>
                  <a
                    [routerLink]="['/queries', m.id]"
                    class="text-sm font-medium underline-offset-4 hover:underline"
                    >{{ m.name }}</a
                  >
                  @if (m.status === 'paused') {
                    <span hlmBadge variant="outline" class="text-warning border-warning/40"
                      >Paused</span
                    >
                  }
                  <span class="text-muted-foreground ms-auto text-xs"
                    >{{ types(m.trackedTypes) }} · added {{ m.addedAt | date: 'MMM d, y' }}</span
                  >
                  @if (removable()) {
                    <button
                      hlmBtn
                      variant="ghost"
                      size="icon-sm"
                      type="button"
                      [attr.aria-label]="'Remove ' + m.name + ' from this view'"
                      [disabled]="members().length <= minMembers"
                      [attr.title]="
                        members().length <= minMembers
                          ? 'A Unified view needs at least ' + minMembers + ' Queries'
                          : null
                      "
                      (click)="askRemove(m)"
                    >
                      <ng-icon name="lucideTrash2" aria-hidden="true" />
                    </button>
                  }
                </li>
              }
            </ul>
            @if (removable() && members().length <= minMembers) {
              <p class="text-muted-foreground mt-2 text-xs">
                A Unified view needs at least {{ minMembers }} Queries: add one before removing
                another.
              </p>
            }
          </div>
        </section>

        <hlm-dialog [state]="pending() ? 'open' : 'closed'" (closed)="pending.set(null)">
          <hlm-dialog-content *hlmDialogPortal class="sm:max-w-md">
            <hlm-dialog-header>
              <h3 hlmDialogTitle>Remove “{{ pending()?.name }}”?</h3>
              <p hlmDialogDescription>
                It leaves this Unified view only; the Query itself keeps running.
                @if (onlyHere() !== undefined) {
                  {{ onlyHere() }} {{ onlyHere() === 1 ? 'Observable' : 'Observables' }} that only
                  this Query found {{ onlyHere() === 1 ? 'disappears' : 'disappear' }} from the
                  view.
                }
              </p>
            </hlm-dialog-header>
            @if (removeError()) {
              <p role="alert" class="text-destructive text-sm">{{ removeError() }}</p>
            }
            <hlm-dialog-footer>
              <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
              <button
                hlmBtn
                variant="destructive"
                type="button"
                [disabled]="removing()"
                (click)="confirmRemove()"
              >
                {{ removing() ? 'Removing…' : 'Remove' }}
              </button>
            </hlm-dialog-footer>
          </hlm-dialog-content>
        </hlm-dialog>
      }
      @case ('alerts') {
        <section hlmCard aria-labelledby="view-alerts-title">
          <div hlmCardHeader>
            <h3 hlmCardTitle id="view-alerts-title">Alert rules</h3>
          </div>
          <div hlmCardContent>
            <app-query-empty-state icon="lucideBell" title="No Alert rules yet">
              Alert rules on Unified views (New hit and Asset hit across all members) are coming
              soon.
            </app-query-empty-state>
          </div>
        </section>
      }
    }
  `,
})
export class LiveViewTab {
  readonly tab = input.required<LiveViewTabName>();
  /** Show Remove per member (for the view's author and Admins). */
  readonly editable = input(false);

  private readonly ctx = inject(UnifiedViewContext);
  private readonly api = inject(UnifiedViewsApi);
  protected readonly minMembers = MIN_VIEW_MEMBERS;
  protected readonly removable = computed(() => this.editable() && this.ctx.canChange());

  protected readonly pending = signal<UnifiedViewMember | null>(null);
  protected readonly removing = signal(false);
  protected readonly removeError = signal('');
  /** Who found what, for the Observables only the pending member found (loaded when asked). */
  private readonly summary = rxResource({
    params: () => (this.pending() ? this.ctx.viewId() : undefined),
    stream: ({ params }) => this.api.summary(params),
  });
  protected readonly onlyHere = computed(() => {
    const id = this.pending()?.id;
    const s = this.summary.hasValue() ? this.summary.value() : undefined;
    return s?.members.find((m) => m.query.id === id)?.unique;
  });

  protected askRemove(m: UnifiedViewMember): void {
    this.removeError.set('');
    this.removing.set(false);
    this.pending.set(m);
  }

  protected async confirmRemove(): Promise<void> {
    const m = this.pending();
    if (!m) {
      return;
    }
    this.removing.set(true);
    try {
      this.ctx.apply(await this.api.removeMember(this.ctx.viewId(), m.id));
      this.pending.set(null);
    } catch (e) {
      this.removeError.set((e as ApiError).message);
    } finally {
      this.removing.set(false);
    }
  }
  protected readonly connectorLabels = CONNECTOR_LABELS;
  protected readonly members = computed(() => this.ctx.value()?.members ?? []);

  protected types(types: readonly string[]): string {
    return types.map((t) => OBSERVABLE_TYPE_LABELS[t as ObservableType] ?? t).join(', ');
  }
}
