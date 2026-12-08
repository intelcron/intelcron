import { DOCUMENT } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { Router, RouterLink } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideCircleAlert, lucideFolderPlus, lucideInfo } from '@ng-icons/lucide';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { HlmInputImports } from '@spartan-ng/helm/input';
import { HlmLabelImports } from '@spartan-ng/helm/label';
import { HlmSelectImports } from '@spartan-ng/helm/select';
import { HlmTextareaImports } from '@spartan-ng/helm/textarea';
import { type ApiError, type Query, QueriesApi } from '../../data-access/queries-api';
import {
  MAX_VIEW_MEMBERS,
  MIN_VIEW_MEMBERS,
  UnifiedViewsApi,
} from '../../data-access/unified-views-api';
import { OBSERVABLE_TYPE_LABELS, type ObservableType } from '../../mock/query-detail';
import { CONNECTOR_LABELS } from '../../mock/query-tree';
import { folderPaths } from '../queries/folder-paths';
import { type NewFolderRequest, NewFolderDialog } from '../queries/new-folder-dialog';
import { type PickerQuery, QueryPicker } from './query-picker';

/** How many Queries the picker loads (the Queries overview's page size limit). */
const PICKER_PAGE_SIZE = 200;

/**
 * Create a Unified view (docs/PRODUCT.md: Unified view): a name, two to fifty member Queries (any Connectors) and
 * an optional Folder, with a live summary of the Connectors and Tracked Observable types it covers and a warning (not a
 * block) for a member that shares no Observable type with the others. `?query=<id>` picks that Query to start with.
 * Analysts and Admins; it costs no quota.
 */
@Component({
  selector: 'app-create-unified-view-page',
  imports: [
    RouterLink,
    NgIcon,
    HlmBadgeImports,
    HlmButtonImports,
    HlmCardImports,
    HlmInputImports,
    HlmLabelImports,
    HlmSelectImports,
    HlmTextareaImports,
    NewFolderDialog,
    QueryPicker,
  ],
  providers: [provideIcons({ lucideCircleAlert, lucideFolderPlus, lucideInfo })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="mx-auto max-w-6xl">
      <form
        class="grid gap-6 lg:grid-cols-3"
        novalidate
        (submit)="$event.preventDefault(); submit()"
      >
        <div class="grid h-fit gap-6 lg:col-span-2">
          <section hlmCard aria-labelledby="view-title">
            <div hlmCardHeader>
              <h2 hlmCardTitle id="view-title">New Unified view</h2>
              <p hlmCardDescription>
                Combine two or more Queries, on any Connectors, into one de-duplicated Observable
                list.
              </p>
            </div>
            <div hlmCardContent class="grid gap-5">
              <div class="grid gap-2">
                <label hlmLabel for="view-name">Name</label>
                <input
                  hlmInput
                  id="view-name"
                  autocomplete="off"
                  placeholder="e.g. Danfoss fridges exposed in NL"
                  [attr.aria-invalid]="nameError() ? 'true' : null"
                  [attr.aria-describedby]="nameError() ? 'view-name-error' : null"
                  [value]="name()"
                  (input)="name.set($any($event.target).value)"
                />
                @if (nameError(); as message) {
                  <p id="view-name-error" class="text-destructive text-sm">{{ message }}</p>
                }
              </div>

              <div class="grid gap-2">
                <label hlmLabel for="view-description"
                  >Description <span class="text-muted-foreground font-normal">(optional)</span></label
                >
                <textarea
                  hlmTextarea
                  id="view-description"
                  rows="3"
                  maxlength="2000"
                  placeholder="What this view combines and why"
                  [attr.aria-invalid]="descriptionError() ? 'true' : null"
                  [attr.aria-describedby]="
                    descriptionError() ? 'view-description-error' : 'view-description-hint'
                  "
                  [value]="description()"
                  (input)="description.set($any($event.target).value)"
                ></textarea>
                @if (descriptionError(); as message) {
                  <p id="view-description-error" class="text-destructive text-sm">{{ message }}</p>
                } @else {
                  <p id="view-description-hint" class="text-muted-foreground text-xs">
                    Up to 2,000 characters; line breaks are kept.
                  </p>
                }
              </div>

              <div class="grid gap-2">
                <span hlmLabel id="view-members-label">Queries</span>
                <p class="text-muted-foreground text-sm">
                  Pick at least {{ minMembers }}. Their existing Observables count as already seen,
                  so creating the view fires no New hit alerts.
                </p>
                @if (queries.error()) {
                  <p role="alert" class="text-destructive text-sm">
                    The Queries could not be loaded.
                  </p>
                } @else if (!queries.hasValue()) {
                  <p class="text-muted-foreground text-sm" aria-live="polite">
                    Loading the Queries…
                  </p>
                } @else {
                  <app-query-picker
                    label="Queries for this view"
                    idPrefix="view-member-"
                    [queries]="pickerQueries()"
                    [max]="maxMembers"
                    [(selected)]="selected"
                  />
                }
                @if (membersError(); as message) {
                  <p id="view-members-error" role="alert" class="text-destructive text-sm">
                    {{ message }}
                  </p>
                }
              </div>

              <div class="grid gap-2">
                <label hlmLabel for="view-folder"
                  >Folder <span class="text-muted-foreground font-normal">(optional)</span></label
                >
                <hlm-select
                  [value]="folder()"
                  [itemToString]="folderLabel"
                  (valueChange)="folder.set($any($event) ?? '')"
                >
                  <hlm-select-trigger buttonId="view-folder" class="w-full">
                    <hlm-select-value placeholder="No folder" />
                  </hlm-select-trigger>
                  <hlm-select-content *hlmSelectPortal>
                    <hlm-select-item value="">No folder</hlm-select-item>
                    @for (f of folders(); track f.id) {
                      <hlm-select-item [value]="f.id">{{ f.path }}</hlm-select-item>
                    }
                  </hlm-select-content>
                </hlm-select>
                @if (folderError(); as message) {
                  <p class="text-destructive text-sm">{{ message }}</p>
                }
                <div>
                  <button
                    hlmBtn
                    variant="link"
                    size="sm"
                    type="button"
                    class="h-auto px-0"
                    (click)="openFolderDialog()"
                  >
                    <ng-icon name="lucideFolderPlus" aria-hidden="true" />New folder…
                  </button>
                </div>
              </div>
            </div>
          </section>
        </div>

        <aside class="grid h-fit gap-6" aria-label="Summary">
          <section hlmCard aria-labelledby="summary-title">
            <div hlmCardHeader>
              <h3 hlmCardTitle id="summary-title">This view</h3>
            </div>
            <div hlmCardContent class="grid gap-4 text-sm">
              <dl class="grid gap-3">
                <div>
                  <dt class="text-muted-foreground text-xs">Queries</dt>
                  <dd class="font-medium">{{ picked().length }}</dd>
                </div>
                <div>
                  <dt class="text-muted-foreground text-xs">Connectors</dt>
                  <dd class="mt-1 flex flex-wrap gap-1">
                    @for (c of connectors(); track c) {
                      <span hlmBadge variant="secondary">{{ c }}</span>
                    } @empty {
                      <span class="text-muted-foreground">None yet</span>
                    }
                  </dd>
                </div>
                <div>
                  <dt class="text-muted-foreground text-xs">New Observables count these types</dt>
                  <dd>{{ trackedText() || 'None yet' }}</dd>
                </div>
              </dl>
              <p class="text-muted-foreground flex items-start gap-1.5 text-xs">
                <ng-icon name="lucideInfo" class="mt-0.5 shrink-0" aria-hidden="true" />
                A Unified view has no Schedule or Runs of its own and costs no quota.
              </p>
              @for (q of noSharedType(); track q.id) {
                <p role="status" class="text-warning flex items-start gap-1.5 text-xs">
                  <ng-icon name="lucideCircleAlert" class="mt-0.5 shrink-0" aria-hidden="true" />
                  “{{ q.name }}” shares no Tracked Observable type with the other Queries, so its
                  Observables will not overlap with theirs.
                </p>
              }
            </div>
          </section>

          <div class="grid gap-2">
            @if (saveError(); as message) {
              <p role="alert" class="text-destructive flex items-start gap-2 text-sm">
                <ng-icon name="lucideCircleAlert" class="mt-0.5 shrink-0" aria-hidden="true" />
                {{ message }}
              </p>
            }
            <button hlmBtn type="submit" [disabled]="saving()">
              {{ saving() ? 'Creating…' : 'Create Unified view' }}
            </button>
            <a hlmBtn variant="ghost" routerLink="/unified-views">Cancel</a>
          </div>
        </aside>
      </form>
    </div>

    <app-new-folder-dialog (create)="createFolder($event)" />
  `,
})
export class CreateUnifiedViewPage {
  private readonly router = inject(Router);
  private readonly document = inject(DOCUMENT);
  protected readonly api = inject(QueriesApi);
  private readonly views = inject(UnifiedViewsApi);
  private readonly folderDialog = viewChild(NewFolderDialog);

  /** `?query=<id>`: start with this Query picked (e.g. from a Query's page). */
  readonly query = input<string>();

  protected readonly minMembers = MIN_VIEW_MEMBERS;
  protected readonly maxMembers = MAX_VIEW_MEMBERS;

  protected readonly name = signal('');
  protected readonly description = signal('');
  protected readonly selected = signal<string[]>([]);
  protected readonly folder = signal('');
  protected readonly showErrors = signal(false);
  protected readonly saving = signal(false);
  protected readonly saveError = signal('');
  /** A server error on one field (its JSON Pointer and message). */
  private readonly serverError = signal<{ pointer: string; message: string } | null>(null);

  /** The Organization's Queries for the picker (deleted ones are not listed). */
  protected readonly queries = rxResource({
    stream: () => this.api.list({ pageSize: PICKER_PAGE_SIZE }),
  });
  private readonly all = computed<readonly Query[]>(() =>
    this.queries.hasValue() ? (this.queries.value()?.items ?? []) : [],
  );
  protected readonly pickerQueries = computed<PickerQuery[]>(() =>
    this.all().map((q) => ({
      id: q.id,
      name: q.name,
      connector: q.connector,
      status: q.status,
      query: q.query,
    })),
  );
  protected readonly picked = computed(() =>
    this.all().filter((q) => this.selected().includes(q.id)),
  );

  protected readonly connectors = computed(() =>
    [...new Set(this.picked().map((q) => q.connector))].map((c) => CONNECTOR_LABELS[c]),
  );
  /** The union of the members' Tracked Observable types (docs/PRODUCT.md: Tracked Observable types). */
  protected readonly trackedText = computed(() =>
    [...new Set(this.picked().flatMap((q) => q.trackedTypes as ObservableType[]))]
      .map((t) => OBSERVABLE_TYPE_LABELS[t])
      .join(', '),
  );
  /** Picked Queries that share no Tracked Observable type with any other picked Query. */
  protected readonly noSharedType = computed(() => {
    const picked = this.picked();
    if (picked.length < 2) {
      return [];
    }
    return picked.filter(
      (q) =>
        !picked.some(
          (o) => o.id !== q.id && o.trackedTypes.some((t) => q.trackedTypes.includes(t)),
        ),
    );
  });

  protected readonly folders = computed(() =>
    folderPaths(this.api.tree.hasValue() ? (this.api.tree.value()?.folders ?? []) : []),
  );
  protected readonly folderLabel = (id: unknown): string =>
    this.folders().find((f) => f.id === id)?.path ?? 'No folder';

  protected readonly nameError = computed(() => {
    const server = this.serverError();
    if (server?.pointer === '/name') {
      return server.message;
    }
    return this.showErrors() && !this.name().trim() ? 'Enter a name.' : '';
  });
  protected readonly descriptionError = computed(() => {
    const server = this.serverError();
    return server?.pointer === '/description' ? server.message : '';
  });
  protected readonly membersError = computed(() => {
    const server = this.serverError();
    if (server?.pointer === '/queryIds') {
      return server.message;
    }
    return this.showErrors() && this.selected().length < MIN_VIEW_MEMBERS
      ? `Pick at least ${MIN_VIEW_MEMBERS} Queries.`
      : '';
  });
  protected readonly folderError = computed(() => {
    const server = this.serverError();
    return server?.pointer === '/folderId' ? server.message : '';
  });

  constructor() {
    // Start with the Query from ?query= picked, once the Queries are loaded.
    effect(() => {
      const id = this.query();
      if (id && this.all().some((q) => q.id === id)) {
        untracked(() => this.selected.update((ids) => (ids.includes(id) ? ids : [id, ...ids])));
      }
    });
    // A changed field clears the server's error about it.
    effect(() => {
      this.name();
      this.description();
      this.selected();
      this.folder();
      untracked(() => this.serverError.set(null));
    });
  }

  protected async submit(): Promise<void> {
    this.showErrors.set(true);
    this.saveError.set('');
    if (!this.name().trim()) {
      this.document.getElementById('view-name')?.focus();
      return;
    }
    if (this.selected().length < MIN_VIEW_MEMBERS) {
      return;
    }
    this.saving.set(true);
    try {
      const view = await this.views.create({
        name: this.name().trim(),
        description: this.description().trim(),
        queryIds: this.selected(),
        folderId: this.folder() || null,
      });
      await this.router.navigate(['/unified-views', view.id]);
    } catch (e) {
      const err = e as ApiError;
      if (err.pointer) {
        this.serverError.set({ pointer: err.pointer, message: err.message });
        if (err.pointer === '/name' || err.pointer === '/description') {
          this.document.getElementById(err.pointer === '/name' ? 'view-name' : 'view-description')?.focus();
        }
      } else {
        this.saveError.set(err.message);
      }
    } finally {
      this.saving.set(false);
    }
  }

  protected openFolderDialog(): void {
    this.folderDialog()?.open(this.folders(), this.folder());
  }

  protected async createFolder(request: NewFolderRequest): Promise<void> {
    try {
      const folder = await this.api.createFolder(request.name, request.parentId);
      this.folderDialog()?.close();
      this.folder.set(folder.id);
    } catch (e) {
      this.folderDialog()?.fail(e as ApiError);
    }
  }
}
