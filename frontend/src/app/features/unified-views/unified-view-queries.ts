import { LiveViewTab } from './live-view-tab';
import { UnifiedViewContext } from './unified-view-context';
import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucidePlus, lucideTrash2 } from '@ng-icons/lucide';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { HlmDialogImports } from '@spartan-ng/helm/dialog';
import { HlmTableImports } from '@spartan-ng/helm/table';
import {
  getMockQueryDetail,
  OBSERVABLE_TYPES_BY_CONNECTOR,
  type ObservableType,
} from '../../mock/query-detail';
import { allMockQueries, CONNECTOR_LABELS, type MockQuery } from '../../mock/query-tree';
import {
  addViewMembers,
  contributions,
  getMockUnifiedViewDetail,
  MIN_VIEW_MEMBERS,
  removeViewMember,
} from '../../mock/unified-view';
import { timeAgo } from '../queries/format';
import { AddViewQueriesDialog, type ViewCandidate } from './add-view-queries-dialog';

const mockTypes = (q: MockQuery): ObservableType[] => [
  ...new Set(OBSERVABLE_TYPES_BY_CONNECTOR[q.connector]),
];

/**
 * Unified view Queries tab: member Queries with what each contributes, Add Query (dialog, also opened
 * via ?add=1 from the header) and Remove (with confirmation; a view keeps at least two Queries).
 * Prototype: membership changes are kept in memory.
 */
@Component({
  selector: 'app-unified-view-queries',
  imports: [
    LiveViewTab,
    RouterLink,
    NgIcon,
    HlmBadgeImports,
    HlmButtonImports,
    HlmCardImports,
    HlmDialogImports,
    HlmTableImports,
    AddViewQueriesDialog,
  ],
  providers: [provideIcons({ lucidePlus, lucideTrash2 })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (!ctx.isMock()) {
      <app-live-view-tab tab="queries" [editable]="true" />
    } @else {
      @if (detail(); as d) {
        <section hlmCard aria-labelledby="view-members-title">
          <div hlmCardHeader>
            <h3 hlmCardTitle id="view-members-title">Member Queries</h3>
            <p hlmCardDescription>
              {{ d.queries.length }} Queries. Paused Queries stay in the view, but their Observables
              no longer update.
            </p>
            <div hlmCardAction>
              <button
                hlmBtn
                size="sm"
                type="button"
                (click)="openAdd()"
                [disabled]="!candidates().length"
              >
                <ng-icon name="lucidePlus" aria-hidden="true" />Add Query
              </button>
            </div>
          </div>
          <div hlmCardContent>
            <div hlmTableContainer>
              <table hlmTable>
                <caption class="sr-only">
                  Member Queries of
                  {{
                    d.view.name
                  }}
                </caption>
                <thead hlmTHead>
                  <tr hlmTr>
                    <th hlmTh scope="col">Query</th>
                    <th hlmTh scope="col">Connector</th>
                    <th hlmTh scope="col">Status</th>
                    <th hlmTh scope="col" class="text-right">Observables contributed</th>
                    <th hlmTh scope="col" class="text-right">Only this Query</th>
                    <th hlmTh scope="col">Last Run</th>
                    <th hlmTh scope="col"><span class="sr-only">Actions</span></th>
                  </tr>
                </thead>
                <tbody hlmTBody>
                  @for (m of members(); track m.query.id) {
                    <tr hlmTr>
                      <td hlmTd class="max-w-72">
                        <a
                          [routerLink]="['/queries', m.query.id]"
                          class="font-medium underline-offset-4 hover:underline"
                          >{{ m.query.name }}</a
                        >
                        <code
                          class="text-muted-foreground block truncate font-mono text-xs"
                          [title]="m.query.query"
                          >{{ m.query.query }}</code
                        >
                      </td>
                      <td hlmTd>{{ connectorLabels[m.query.connector] }}</td>
                      <td hlmTd>
                        @if (m.query.status === 'active') {
                          <span hlmBadge variant="outline" class="text-success border-success/40"
                            >Active</span
                          >
                        } @else {
                          <span
                            hlmBadge
                            variant="outline"
                            class="text-warning border-warning/40"
                            title="Stays in the view; Observables no longer update"
                          >
                            Paused
                          </span>
                        }
                      </td>
                      <td hlmTd class="text-right tabular-nums">{{ m.found }}</td>
                      <td hlmTd class="text-right tabular-nums">{{ m.unique }}</td>
                      <td hlmTd class="text-muted-foreground whitespace-nowrap">
                        {{ m.lastRunAt ? timeAgo(m.lastRunAt) : 'Never' }}
                      </td>
                      <td hlmTd class="text-right">
                        <button
                          hlmBtn
                          variant="ghost"
                          size="sm"
                          type="button"
                          [disabled]="!canRemove()"
                          [attr.aria-label]="'Remove ' + m.query.name + ' from this Unified view'"
                          [title]="
                            canRemove()
                              ? 'Remove from this Unified view'
                              : 'A Unified view needs at least ' + minMembers + ' Queries'
                          "
                          (click)="pendingRemove.set(m.query.id)"
                        >
                          <ng-icon name="lucideTrash2" aria-hidden="true" />Remove
                        </button>
                      </td>
                    </tr>
                  }
                </tbody>
              </table>
            </div>
            @if (!canRemove()) {
              <p class="text-muted-foreground mt-3 text-xs">
                A Unified view needs at least {{ minMembers }} Queries, so Remove is off.
              </p>
            }
          </div>
        </section>

        <app-add-view-queries-dialog
          [open]="addOpen()"
          [viewName]="d.view.name"
          [candidates]="candidates()"
          [memberTypes]="memberTypes()"
          (added)="addMembers($event)"
          (closed)="closeAdd()"
        />

        <hlm-dialog
          [state]="pendingRemove() ? 'open' : 'closed'"
          (closed)="pendingRemove.set(null)"
        >
          <hlm-dialog-content *hlmDialogPortal class="sm:max-w-md">
            <hlm-dialog-header>
              <h3 hlmDialogTitle>Remove “{{ pending()?.query?.name }}”?</h3>
              <p hlmDialogDescription>
                It leaves this Unified view only; the Query itself keeps running.
                {{ pending()?.unique }} Observables that only this Query found disappear from the
                view.
              </p>
            </hlm-dialog-header>
            <hlm-dialog-footer>
              <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
              <button hlmBtn variant="destructive" type="button" (click)="confirmRemove()">
                Remove
              </button>
            </hlm-dialog-footer>
          </hlm-dialog-content>
        </hlm-dialog>
      }
    }
  `,
})
export class UnifiedViewQueries {
  protected readonly ctx = inject(UnifiedViewContext);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);

  /** Parent route param + `?add=1` to open the Add Query dialog. */
  readonly viewId = input('');
  readonly add = input<string>();

  protected readonly detail = computed(() => getMockUnifiedViewDetail(this.viewId()));
  protected readonly minMembers = MIN_VIEW_MEMBERS;
  protected readonly connectorLabels = CONNECTOR_LABELS;
  protected readonly timeAgo = timeAgo;

  protected readonly members = computed(() => {
    const d = this.detail();
    return d
      ? contributions(d).map((c) => ({
          ...c,
          lastRunAt: getMockQueryDetail(c.query.id)?.runs[0]?.startedAt,
        }))
      : [];
  });

  protected readonly candidates = computed<ViewCandidate[]>(() => {
    const ids = this.detail()?.view.queryIds ?? [];
    return allMockQueries()
      .map(({ query }) => ({ ...query, types: mockTypes(query) }))
      .filter((q) => !ids.includes(q.id));
  });
  protected readonly memberTypes = computed(() =>
    (this.detail()?.queries ?? []).flatMap(mockTypes),
  );

  protected readonly canRemove = computed(
    () => (this.detail()?.queries.length ?? 0) > MIN_VIEW_MEMBERS,
  );

  private readonly addRequested = signal(false);
  protected readonly addOpen = computed(() => this.addRequested() || this.add() === '1');

  protected readonly pendingRemove = signal<string | null>(null);
  protected readonly pending = computed(() =>
    this.members().find((m) => m.query.id === this.pendingRemove()),
  );

  protected openAdd(): void {
    this.addRequested.set(true);
  }

  protected closeAdd(): void {
    this.addRequested.set(false);
    if (this.add()) {
      void this.router.navigate([], {
        relativeTo: this.route,
        queryParams: { add: null },
        queryParamsHandling: 'merge',
        replaceUrl: true,
      });
    }
  }

  protected addMembers(ids: string[]): void {
    addViewMembers(this.viewId(), ids);
    this.closeAdd();
  }

  protected confirmRemove(): void {
    const id = this.pendingRemove();
    if (id) {
      removeViewMember(this.viewId(), id);
    }
    this.pendingRemove.set(null);
  }
}
