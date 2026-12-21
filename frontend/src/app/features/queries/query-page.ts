import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  linkedSignal,
  signal,
  viewChild,
} from '@angular/core';
import { Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import {
  lucideClock,
  lucideCrosshair,
  lucideLayers,
  lucidePause,
  lucidePencil,
  lucidePlay,
  lucidePlug,
  lucideRefreshCw,
  lucideTrash2,
} from '@ng-icons/lucide';
import { toast } from '@spartan-ng/brain/sonner';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmBreadcrumbImports } from '@spartan-ng/helm/breadcrumb';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { ExpandableText } from 'ui';
import { OBSERVABLE_TYPE_LABELS } from '../../mock/query-detail';
import { AuthService } from '../../data-access/auth';
import { type ApiError, QueriesApi } from '../../data-access/queries-api';
import { CONNECTOR_LABELS, findMockQuery } from '../../mock/query-tree';
import { trackedTypes, typeList } from '../../mock/tracked-types';
import { DeleteQueryDialog } from './delete-query-dialog';
import { folderChain } from './folder-paths';
import { QueryContext } from './query-context';
import { scheduleText } from './schedules';

/** What the header shows, from the API or (for prototype ids like q-s7-shodan) the mock data. */
interface Header {
  mock: boolean;
  name: string;
  status: 'active' | 'paused';
  connectorLabel: string;
  schedule: string;
  trackedText: string;
  query: string;
  folders: { id: string; name: string }[];
  views: { id: string; name: string }[];
}

/**
 * Query detail layout: header (name, status/Connector/Schedule labels, query string, actions)
 * and tab navigation to the Overview, Observables, Runs and Alerts sub-pages (child routes). Real Queries show
 * the same tabs and cards as the prototype, each with an empty state until there is data; their Schedule,
 * Tracked Observable types, Max results and authorship are in the Overview's Info card, not the header.
 */
@Component({
  selector: 'app-query-page',
  imports: [
    RouterOutlet,
    RouterLink,
    RouterLinkActive,
    NgIcon,
    HlmBadgeImports,
    HlmBreadcrumbImports,
    HlmButtonImports,
    DeleteQueryDialog,
    ExpandableText,
  ],
  providers: [
    QueryContext,
    provideIcons({
      lucidePlug,
      lucideClock,
      lucideCrosshair,
      lucideLayers,
      lucidePause,
      lucidePlay,
      lucideRefreshCw,
      lucidePencil,
      lucideTrash2,
    }),
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (header(); as f) {
      <div class="mx-auto max-w-7xl space-y-6">
        <header class="space-y-4">
          <nav hlmBreadcrumb>
            <ol hlmBreadcrumbList>
              <li hlmBreadcrumbItem><a hlmBreadcrumbLink link="/queries">Queries</a></li>
              @for (folder of f.folders; track folder.id) {
                <li hlmBreadcrumbSeparator></li>
                <li hlmBreadcrumbItem>{{ folder.name }}</li>
              }
              <li hlmBreadcrumbSeparator></li>
              <li hlmBreadcrumbItem>
                <span hlmBreadcrumbPage [title]="f.name">{{ f.name }}</span>
              </li>
            </ol>
          </nav>

          <div class="flex flex-col gap-4 lg:flex-row lg:items-start lg:justify-between">
            <div class="min-w-0 space-y-3">
              <div class="flex flex-wrap items-center gap-x-3 gap-y-2">
                <h2
                  class="max-w-full min-w-0 text-2xl font-semibold tracking-tight wrap-break-word"
                >
                  {{ f.name }}
                </h2>
                <ul
                  class="flex flex-wrap items-center gap-2 *:flex *:items-center"
                  aria-label="Query properties"
                >
                  <li>
                    @if (f.status === 'active') {
                      <span
                        hlmBadge
                        variant="outline"
                        class="text-success border-success/40 gap-1.5"
                      >
                        <span class="bg-success size-1.5 rounded-full" aria-hidden="true"></span
                        >Active
                      </span>
                    } @else {
                      <span
                        hlmBadge
                        variant="outline"
                        class="text-warning border-warning/40 gap-1.5"
                      >
                        <span class="bg-warning size-1.5 rounded-full" aria-hidden="true"></span
                        >Paused
                      </span>
                    }
                  </li>
                  <li>
                    <span hlmBadge variant="secondary" class="gap-1">
                      <ng-icon name="lucidePlug" aria-hidden="true" />
                      <span class="sr-only">Connector:</span>{{ f.connectorLabel }}
                    </span>
                  </li>
                  @if (f.mock) {
                    <li>
                      <span hlmBadge variant="secondary" class="gap-1">
                        <ng-icon name="lucideClock" aria-hidden="true" />
                        <span class="sr-only">Schedule:</span>{{ f.schedule }}
                      </span>
                    </li>
                    <li>
                      <span
                        hlmBadge
                        variant="secondary"
                        class="gap-1"
                        title="Tracked Observable types: what counts as new"
                      >
                        <ng-icon name="lucideCrosshair" aria-hidden="true" />
                        <span class="sr-only">Tracked Observable types:</span>{{ f.trackedText }}
                      </span>
                    </li>
                  }
                </ul>
              </div>
              @if (f.views.length) {
                <p
                  class="text-muted-foreground flex flex-wrap items-center gap-x-1.5 gap-y-1 text-sm"
                >
                  <ng-icon name="lucideLayers" aria-hidden="true" />
                  <span>Part of</span>
                  @for (view of f.views; track view.id; let last = $last) {
                    <span>
                      <a
                        [routerLink]="['/unified-views', view.id]"
                        class="text-foreground font-medium underline-offset-4 hover:underline"
                        >{{ view.name }}</a>{{ last ? '' : ',' }}
                    </span>
                  }
                </p>
              }
              <ui-expandable-text
                class="bg-muted text-muted-foreground w-fit max-w-full rounded-md px-3 py-1.5 text-sm"
                mono
                label="Full query string"
                [text]="f.query"
                [maxChars]="160"
                [maxLines]="2"
              />
            </div>

            @if (f.mock) {
              <div class="flex shrink-0 gap-2">
                <button hlmBtn variant="outline" size="sm" type="button">
                  <ng-icon name="lucidePencil" aria-hidden="true" />Edit
                </button>
                <button hlmBtn variant="outline" size="sm" type="button" (click)="toggleStatus()">
                  @if (status() === 'active') {
                    <ng-icon name="lucidePause" aria-hidden="true" />Pause
                  } @else {
                    <ng-icon name="lucidePlay" aria-hidden="true" />Resume
                  }
                </button>
                <button hlmBtn size="sm" type="button" [disabled]="status() === 'paused'">
                  <ng-icon name="lucideRefreshCw" aria-hidden="true" />Run now
                </button>
              </div>
            } @else if (canChange()) {
              <div class="flex shrink-0 flex-col items-end gap-1">
                <div class="flex gap-2">
                  <a
                    hlmBtn
                    variant="outline"
                    size="sm"
                    [routerLink]="['/queries', queryId(), 'edit']"
                  >
                    <ng-icon name="lucidePencil" aria-hidden="true" />Edit
                  </a>
                  <button
                    hlmBtn
                    variant="outline"
                    size="sm"
                    type="button"
                    [disabled]="changing()"
                    (click)="setRealStatus(f.status === 'active' ? 'paused' : 'active')"
                  >
                    @if (f.status === 'active') {
                      <ng-icon name="lucidePause" aria-hidden="true" />Pause
                    } @else {
                      <ng-icon name="lucidePlay" aria-hidden="true" />Resume
                    }
                  </button>
                  <button
                    hlmBtn
                    size="sm"
                    type="button"
                    [disabled]="!!runNowBlocker() || starting()"
                    [attr.aria-describedby]="runNowBlocker() ? 'run-now-hint' : null"
                    [title]="runNowBlocker() ?? 'Queue a Run now, outside the Schedule'"
                    (click)="runNow()"
                  >
                    <ng-icon
                      name="lucideRefreshCw"
                      aria-hidden="true"
                      [class.motion-safe:animate-spin]="!!ctx.activeRun()"
                    />Run now
                  </button>
                  <button
                    hlmBtn
                    variant="outline"
                    size="sm"
                    type="button"
                    class="text-destructive"
                    [attr.aria-label]="'Delete ' + f.name"
                    title="Delete this Query"
                    (click)="deleteDialog().open(f.name)"
                  >
                    <ng-icon name="lucideTrash2" aria-hidden="true" />
                  </button>
                </div>
                @if (runNowBlocker(); as hint) {
                  <p id="run-now-hint" class="text-muted-foreground text-xs">{{ hint }}</p>
                }
              </div>
            }
          </div>
        </header>

        <p class="sr-only" aria-live="polite">{{ ctx.announcement() }}</p>

        <nav aria-label="Query sections" class="border-b">
          <ul class="-mb-px flex gap-6 overflow-x-auto">
            @for (tab of tabs; track tab.path) {
              <li>
                <a
                  [routerLink]="tab.path"
                  routerLinkActive
                  ariaCurrentWhenActive="page"
                  class="text-muted-foreground hover:text-foreground aria-[current=page]:border-primary aria-[current=page]:text-foreground inline-block border-b-2 border-transparent pb-2.5 text-sm font-medium whitespace-nowrap transition-colors"
                  >{{ tab.label }}</a
                >
              </li>
            }
          </ul>
        </nav>

        <router-outlet />
      </div>
      <app-delete-query-dialog (confirm)="deleteQuery()" />
    } @else if (apiQuery.isLoading()) {
      <p class="text-muted-foreground mx-auto max-w-7xl text-sm">Loading the Query…</p>
    } @else {
      <section class="mx-auto max-w-7xl space-y-2">
        <h2 class="text-2xl font-semibold tracking-tight">Query not found</h2>
        <p class="text-muted-foreground">There is no Query with this id in your Organization.</p>
      </section>
    }
  `,
})
export class QueryPage {
  /** Route param `:queryId` (withComponentInputBinding). */
  readonly queryId = input('');

  protected readonly tabs = [
    { label: 'Overview', path: 'overview' },
    { label: 'Observables', path: 'observables' },
    { label: 'Runs', path: 'runs' },
    { label: 'Assets', path: 'assets' },
    { label: 'Alerts', path: 'alerts' },
  ] as const;

  private readonly api = inject(QueriesApi);
  /** The Query and its Runs for the header and every tab. */
  protected readonly ctx = inject(QueryContext);
  /** Prototype ids (q-…) still open the mock pages the Unified views and Observables pages link to. */
  private readonly found = computed(() =>
    this.ctx.isMock() ? findMockQuery(this.queryId()) : undefined,
  );
  protected readonly apiQuery = this.ctx.query;

  constructor() {
    effect(() => this.ctx.queryId.set(this.queryId()));
  }

  protected readonly header = computed<Header | undefined>(() => {
    const f = this.found();
    if (f) {
      return {
        mock: true,
        name: f.query.name,
        status: this.status(),
        connectorLabel: CONNECTOR_LABELS[f.query.connector],
        schedule: f.query.schedule,
        trackedText: typeList(trackedTypes(f.query), OBSERVABLE_TYPE_LABELS),
        query: f.query.query,
        folders: f.folders,
        views: f.views,
      };
    }
    const q = this.apiQuery.hasValue() ? this.apiQuery.value() : undefined;
    if (!q) {
      return undefined;
    }
    const folders = this.api.tree.hasValue() ? (this.api.tree.value()?.folders ?? []) : [];
    return {
      mock: false,
      name: q.name,
      status: q.status,
      connectorLabel: CONNECTOR_LABELS[q.connector],
      schedule: scheduleText(q.schedule),
      trackedText: typeList(q.trackedTypes, OBSERVABLE_TYPE_LABELS),
      query: q.query,
      folders: folderChain(folders, q.folderId),
      views: [],
    };
  });

  private readonly auth = inject(AuthService);
  /** Admins change any Query, Analysts their own (ADR-0010). */
  protected readonly canChange = computed(() => {
    const me = this.auth.user();
    const q = this.apiQuery.hasValue() ? this.apiQuery.value() : undefined;
    return !!me && !!q && (me.role === 'admin' || (me.role === 'analyst' && q.author.id === me.id));
  });
  protected readonly changing = signal(false);

  protected readonly starting = signal(false);
  /** Why Run now is not possible right now, if so. */
  protected readonly runNowBlocker = computed(() => {
    const q = this.apiQuery.hasValue() ? this.apiQuery.value() : undefined;
    const active = this.ctx.activeRun();
    if (active) {
      return `A Run is ${active.status === 'queued' ? 'queued' : 'running'}.`;
    }
    return q?.status === 'paused' ? 'Paused: resume to run it.' : undefined;
  });

  /**
   * Queues a Run at once; it shows in the Runs table right away and the page follows it. A refusal (e.g. the
   * Connector is disabled) shows as an error toast.
   */
  protected async runNow(): Promise<void> {
    this.starting.set(true);
    try {
      this.ctx.runStarted(await this.api.runNow(this.queryId()));
    } catch (e) {
      toast.error((e as ApiError).message);
      this.ctx.runList.reload();
    } finally {
      this.starting.set(false);
    }
  }

  /** Pause or resume a real Query (PATCH status on its latest version), then reload it; errors as a toast. */
  protected async setRealStatus(status: 'active' | 'paused'): Promise<void> {
    this.changing.set(true);
    try {
      await this.api.setStatus(this.queryId(), status);
      this.apiQuery.reload();
    } catch (e) {
      toast.error((e as ApiError).message);
    } finally {
      this.changing.set(false);
    }
  }

  private readonly router = inject(Router);
  protected readonly deleteDialog = viewChild.required(DeleteQueryDialog);

  /** Deletes the Query (soft delete) and goes to the Queries overview, which no longer lists it. */
  protected async deleteQuery(): Promise<void> {
    try {
      await this.api.remove(this.queryId());
      this.deleteDialog().close();
      await this.router.navigate(['/queries']);
    } catch (e) {
      this.deleteDialog().fail(e as ApiError);
    }
  }

  /** Mock: Pause/Resume only changes local state. */
  protected readonly status = linkedSignal<'active' | 'paused'>(
    () => this.found()?.query.status ?? 'active',
  );

  protected toggleStatus(): void {
    this.status.update((s) => (s === 'active' ? 'paused' : 'active'));
  }
}
