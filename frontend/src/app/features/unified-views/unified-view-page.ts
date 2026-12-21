import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  signal,
  viewChild,
} from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { QueriesApi } from '../../data-access/queries-api';
import {
  type ApiError,
  MAX_VIEW_MEMBERS,
  MIN_VIEW_MEMBERS,
  UnifiedViewsApi,
} from '../../data-access/unified-views-api';
import type { ObservableType } from '../../mock/query-detail';
import { folderChain, folderPaths } from '../queries/folder-paths';
import { type NewFolderRequest, NewFolderDialog } from '../queries/new-folder-dialog';
import { AddViewQueriesDialog, type ViewCandidate } from './add-view-queries-dialog';
import { DeleteViewDialog } from './delete-view-dialog';
import { EditViewDialog, type ViewEdit } from './edit-view-dialog';
import { UnifiedViewContext } from './unified-view-context';

/** Enough for the Add Query picker (the Organization has hundreds of Queries at most). */
const PICKER_PAGE_SIZE = 200;
import { NgIcon, provideIcons } from '@ng-icons/core';
import {
  lucideClock,
  lucideEllipsis,
  lucideInfo,
  lucidePencil,
  lucidePlus,
  lucideTrash2,
  lucideUser,
} from '@ng-icons/lucide';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmBreadcrumbImports } from '@spartan-ng/helm/breadcrumb';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmDropdownMenuImports } from '@spartan-ng/helm/dropdown-menu';
import { CONNECTOR_LABELS, MOCK_USERS } from '../../mock/query-tree';
import { getMockUnifiedViewDetail } from '../../mock/unified-view';
import { timeAgo } from '../queries/format';

/**
 * Unified view detail layout: header (name, author, members, Connectors, last update, actions) and
 * tabs to Overview, Observables, Queries and Alerts (child routes). Same structure as the Query page.
 */
@Component({
  selector: 'app-unified-view-page',
  imports: [
    RouterOutlet,
    RouterLink,
    RouterLinkActive,
    NgIcon,
    HlmBadgeImports,
    HlmBreadcrumbImports,
    HlmButtonImports,
    HlmDropdownMenuImports,
    EditViewDialog,
    NewFolderDialog,
    DeleteViewDialog,
    AddViewQueriesDialog,
  ],
  providers: [
    UnifiedViewContext,
    provideIcons({
      lucideClock,
      lucideEllipsis,
      lucideInfo,
      lucidePencil,
      lucidePlus,
      lucideTrash2,
      lucideUser,
    }),
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (!ctx.isMock()) {
      @if (ctx.value(); as v) {
        <div class="mx-auto max-w-7xl space-y-6">
          <header class="space-y-4">
            <nav hlmBreadcrumb>
              <ol hlmBreadcrumbList>
                <li hlmBreadcrumbItem>
                  <a hlmBreadcrumbLink link="/unified-views">Unified views</a>
                </li>
                @for (folder of liveFolders(); track folder.id) {
                  <li hlmBreadcrumbSeparator></li>
                  <li hlmBreadcrumbItem>{{ folder.name }}</li>
                }
                <li hlmBreadcrumbSeparator></li>
                <li hlmBreadcrumbItem>
                  <span hlmBreadcrumbPage [title]="v.name">{{ v.name }}</span>
                </li>
              </ol>
            </nav>
            <div class="flex flex-col gap-4 lg:flex-row lg:items-start lg:justify-between">
              <div class="min-w-0 space-y-3">
                <div class="flex flex-wrap items-center gap-x-3 gap-y-2">
                  <h2
                    class="max-w-full min-w-0 text-2xl font-semibold tracking-tight wrap-break-word"
                  >
                    {{ v.name }}
                  </h2>
                  <ul
                    class="flex flex-wrap items-center gap-2"
                    aria-label="Unified view properties"
                  >
                    <li>
                      <span hlmBadge variant="secondary" class="gap-1">
                        <ng-icon name="lucideUser" aria-hidden="true" /><span class="sr-only"
                          >Author:</span
                        >{{ v.author.displayName }}
                      </span>
                    </li>
                    <li>
                      <span hlmBadge variant="secondary"
                        >{{ v.members.length }}
                        {{ v.members.length === 1 ? 'Query' : 'Queries' }}</span
                      >
                    </li>
                  </ul>
                </div>
                <p class="text-muted-foreground flex items-center gap-1.5 text-sm">
                  <ng-icon name="lucideInfo" aria-hidden="true" />
                  Combines the Observables of its Queries. It has no Schedule or Runs of its own and
                  costs no quota.
                </p>
                @if (v.members.length < minMembers) {
                  <p role="status" class="text-warning text-sm">
                    A Query of this view was deleted: a Unified view needs at least
                    {{ minMembers }} Queries.
                    @if (ctx.canChange()) {
                      Add another Query.
                    }
                  </p>
                }
                @if (actionError()) {
                  <p role="alert" class="text-destructive text-sm">{{ actionError() }}</p>
                }
              </div>

              @if (ctx.canChange()) {
                <div class="flex shrink-0 gap-2">
                  <button hlmBtn variant="outline" size="sm" type="button" (click)="openEdit()">
                    <ng-icon name="lucidePencil" aria-hidden="true" />Edit
                  </button>
                  <button
                    hlmBtn
                    size="sm"
                    type="button"
                    [disabled]="v.members.length >= maxMembers"
                    (click)="openAdd()"
                  >
                    <ng-icon name="lucidePlus" aria-hidden="true" />Add Query
                  </button>
                  <button
                    hlmBtn
                    variant="outline"
                    size="icon-sm"
                    type="button"
                    aria-label="More actions"
                    [hlmDropdownMenuTrigger]="liveMore"
                    align="end"
                  >
                    <ng-icon name="lucideEllipsis" aria-hidden="true" />
                  </button>
                  <ng-template #liveMore>
                    <hlm-dropdown-menu class="w-48">
                      <button
                        hlmDropdownMenuItem
                        type="button"
                        class="text-destructive"
                        (click)="deleteDialog().open(v.name)"
                      >
                        <ng-icon name="lucideTrash2" aria-hidden="true" />Delete Unified view
                      </button>
                    </hlm-dropdown-menu>
                  </ng-template>
                </div>
              }
            </div>
          </header>

          <nav aria-label="Unified view sections" class="border-b">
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
      } @else if (ctx.view.error()) {
        <section class="mx-auto max-w-7xl space-y-2">
          <h2 class="text-2xl font-semibold tracking-tight">Unified view not found</h2>
          <p class="text-muted-foreground">
            There is no Unified view with this id in your Organization.
          </p>
        </section>
      } @else {
        <p class="text-muted-foreground mx-auto max-w-7xl text-sm" aria-live="polite">
          Loading the Unified view…
        </p>
      }
    } @else if (detail(); as d) {
      <div class="mx-auto max-w-7xl space-y-6">
        <header class="space-y-4">
          <nav hlmBreadcrumb>
            <ol hlmBreadcrumbList>
              <li hlmBreadcrumbItem>
                <a hlmBreadcrumbLink link="/unified-views">Unified views</a>
              </li>
              @for (folder of d.folders; track folder.id) {
                <li hlmBreadcrumbSeparator></li>
                <li hlmBreadcrumbItem>{{ folder.name }}</li>
              }
              <li hlmBreadcrumbSeparator></li>
              <li hlmBreadcrumbItem>
                <span hlmBreadcrumbPage [title]="d.view.name">{{ d.view.name }}</span>
              </li>
            </ol>
          </nav>

          <div class="flex flex-col gap-4 lg:flex-row lg:items-start lg:justify-between">
            <div class="min-w-0 space-y-3">
              <div class="flex flex-wrap items-center gap-x-3 gap-y-2">
                <h2
                  class="max-w-full min-w-0 text-2xl font-semibold tracking-tight wrap-break-word"
                >
                  {{ d.view.name }}
                </h2>
                <ul class="flex flex-wrap items-center gap-2" aria-label="Unified view properties">
                  <li>
                    <span hlmBadge variant="secondary" class="gap-1">
                      <ng-icon name="lucideUser" aria-hidden="true" /><span class="sr-only"
                        >Author:</span
                      >{{ authorName() }}
                    </span>
                  </li>
                  <li>
                    <span hlmBadge variant="secondary">{{ d.queries.length }} Queries</span>
                  </li>
                  @for (c of connectorLabels(); track c) {
                    <li>
                      <span hlmBadge variant="outline"
                        ><span class="sr-only">Connector:</span>{{ c }}</span
                      >
                    </li>
                  }
                  @if (d.lastUpdated) {
                    <li>
                      <span hlmBadge variant="secondary" class="gap-1">
                        <ng-icon name="lucideClock" aria-hidden="true" />Updated
                        {{ timeAgo(d.lastUpdated) }}
                      </span>
                    </li>
                  }
                </ul>
              </div>
              <p class="text-muted-foreground flex items-center gap-1.5 text-sm">
                <ng-icon name="lucideInfo" aria-hidden="true" />
                Combines the Observables of its Queries. It has no Schedule or Runs of its own and
                costs no quota.
              </p>
            </div>

            <div class="flex shrink-0 gap-2">
              <button hlmBtn variant="outline" size="sm" type="button">
                <ng-icon name="lucidePencil" aria-hidden="true" />Edit
              </button>
              <a hlmBtn size="sm" routerLink="queries" [queryParams]="{ add: 1 }"
                ><ng-icon name="lucidePlus" aria-hidden="true" />Add Query</a
              >
              <button
                hlmBtn
                variant="outline"
                size="icon-sm"
                type="button"
                aria-label="More actions"
                [hlmDropdownMenuTrigger]="more"
                align="end"
              >
                <ng-icon name="lucideEllipsis" aria-hidden="true" />
              </button>
              <ng-template #more>
                <hlm-dropdown-menu class="w-48">
                  <button hlmDropdownMenuItem type="button" class="text-destructive">
                    <ng-icon name="lucideTrash2" aria-hidden="true" />Delete Unified view
                  </button>
                </hlm-dropdown-menu>
              </ng-template>
            </div>
          </div>
        </header>

        <nav aria-label="Unified view sections" class="border-b">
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
    } @else {
      <section class="mx-auto max-w-7xl space-y-2">
        <h2 class="text-2xl font-semibold tracking-tight">Unified view not found</h2>
        <p class="text-muted-foreground">
          No Unified view with id "{{ viewId() }}" in the mock data.
        </p>
      </section>
    }
    <app-edit-view-dialog (save)="saveEdit($event)" (newFolder)="folderDialog().open(folders())" />
    <app-new-folder-dialog (create)="createFolder($event)" />
    <app-delete-view-dialog (confirm)="deleteView()" />
    <app-add-view-queries-dialog
      [open]="addOpen()"
      [viewName]="ctx.value()?.name ?? ''"
      [candidates]="candidates()"
      [memberTypes]="memberTypes()"
      [busy]="adding()"
      [error]="addError()"
      (added)="addMembers($event)"
      (closed)="addOpen.set(false)"
    />
  `,
})
export class UnifiedViewPage {
  /** Route param `:viewId`. */
  readonly viewId = input('');

  protected readonly ctx = inject(UnifiedViewContext);
  private readonly queries = inject(QueriesApi);
  protected readonly connectorNames = CONNECTOR_LABELS;
  /** The real view's Folder and the Folders above it, for the breadcrumb. */
  protected readonly liveFolders = computed(() =>
    folderChain(
      this.queries.tree.hasValue() ? (this.queries.tree.value()?.folders ?? []) : [],
      this.ctx.value()?.folderId ?? null,
    ),
  );

  constructor() {
    effect(() => this.ctx.viewId.set(this.viewId()));
  }

  private readonly api = inject(UnifiedViewsApi);
  private readonly router = inject(Router);
  protected readonly minMembers = MIN_VIEW_MEMBERS;
  protected readonly maxMembers = MAX_VIEW_MEMBERS;
  protected readonly actionError = signal('');

  protected readonly folders = computed(() =>
    folderPaths(this.queries.tree.hasValue() ? (this.queries.tree.value()?.folders ?? []) : []),
  );

  protected readonly editDialog = viewChild.required(EditViewDialog);
  protected readonly folderDialog = viewChild.required(NewFolderDialog);
  protected readonly deleteDialog = viewChild.required(DeleteViewDialog);

  protected openEdit(): void {
    const v = this.ctx.value();
    if (v) {
      this.editDialog().open(
        { name: v.name, description: v.description, folderId: v.folderId ?? '' },
        this.folders(),
      );
    }
  }

  protected async saveEdit(edit: ViewEdit): Promise<void> {
    try {
      this.ctx.apply(await this.api.update(this.ctx.viewId(), edit, this.ctx.etag()));
      this.editDialog().close();
    } catch (e) {
      this.editDialog().fail(e as ApiError);
    }
  }

  protected async createFolder(request: NewFolderRequest): Promise<void> {
    try {
      const folder = await this.queries.createFolder(request.name, request.parentId);
      this.folderDialog().close();
      const folders = folderPaths([
        ...(this.queries.tree.hasValue() ? (this.queries.tree.value()?.folders ?? []) : []),
        folder,
      ]);
      this.editDialog().useFolder(folders, folder.id);
    } catch (e) {
      this.folderDialog().fail(e as ApiError);
    }
  }

  protected async deleteView(): Promise<void> {
    try {
      await this.api.delete(this.ctx.viewId());
      this.deleteDialog().close();
      await this.router.navigate(['/unified-views']);
    } catch (e) {
      this.deleteDialog().fail(e as ApiError);
    }
  }

  // Add Query: the Organization's Queries that are not members yet, loaded when the dialog opens.
  protected readonly addOpen = signal(false);
  protected readonly adding = signal(false);
  protected readonly addError = signal('');
  private readonly allQueries = rxResource({
    params: () => (this.addOpen() ? PICKER_PAGE_SIZE : undefined),
    stream: ({ params }) => this.queries.list({ pageSize: params }),
  });
  protected readonly candidates = computed<ViewCandidate[]>(() => {
    const members = new Set((this.ctx.value()?.members ?? []).map((m) => m.id));
    const items = this.allQueries.hasValue() ? (this.allQueries.value()?.items ?? []) : [];
    return items
      .filter((q) => !members.has(q.id))
      .map((q) => ({
        id: q.id,
        name: q.name,
        connector: q.connector,
        status: q.status,
        query: q.query,
        types: q.trackedTypes as ObservableType[],
      }));
  });
  protected readonly memberTypes = computed(() =>
    (this.ctx.value()?.members ?? []).flatMap((m) => m.trackedTypes as ObservableType[]),
  );

  protected openAdd(): void {
    this.addError.set('');
    this.addOpen.set(true);
  }

  protected async addMembers(ids: string[]): Promise<void> {
    this.adding.set(true);
    this.addError.set('');
    try {
      this.ctx.apply(await this.api.addMembers(this.ctx.viewId(), ids));
      this.addOpen.set(false);
    } catch (e) {
      this.addError.set((e as ApiError).message);
    } finally {
      this.adding.set(false);
    }
  }

  protected ago(iso: string): string {
    return timeAgo(new Date(iso), new Date());
  }

  protected readonly tabs = [
    { label: 'Overview', path: 'overview' },
    { label: 'Observables', path: 'observables' },
    { label: 'Queries', path: 'queries' },
    { label: 'Assets', path: 'assets' },
    { label: 'Alerts', path: 'alerts' },
  ] as const;

  protected readonly detail = computed(() => getMockUnifiedViewDetail(this.viewId()));
  protected readonly authorName = computed(() => {
    const author = this.detail()?.view.author ?? '';
    return MOCK_USERS.find((u) => u.username === author)?.displayName ?? author;
  });
  protected readonly connectorLabels = computed(() => [
    ...new Set((this.detail()?.queries ?? []).map((q) => CONNECTOR_LABELS[q.connector])),
  ]);
  protected readonly timeAgo = timeAgo;
}
