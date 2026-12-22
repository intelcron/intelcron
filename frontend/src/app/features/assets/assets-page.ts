import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { NgIcon, provideIcons } from '@ng-icons/core';
import {
  lucideBellOff,
  lucideBellRing,
  lucidePlus,
  lucideTrash2,
  lucideUpload,
} from '@ng-icons/lucide';
import { toast } from '@spartan-ng/brain/sonner';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import type { SortingState } from '@tanstack/angular-table';
import { map } from 'rxjs';
import {
  ExportButton,
  type FacetOption,
  FilterDialog,
  type FilterDialogResult,
  type FilterField,
} from 'ui';
import type { FacetValue } from '../../api/generated/models/facet-value';
import {
  ASSET_TYPE_LABELS,
  type ApiError,
  type AssetBulk,
  type AssetImportResult,
  AssetsApi,
  type AssetType,
} from '../../data-access/assets-api';
import { AuthService } from '../../data-access/auth';
import { downloadCsv, saveCsvFile } from '../../data-access/csv-file';
import { QueriesApi } from '../../data-access/queries-api';
import {
  encodedListParam,
  formatSort,
  fromSorting,
  injectUrlState,
  listParam,
  pageParam,
  sortParam,
  textParam,
  toSorting,
  type UrlSort,
} from '../../routing/url-state';
import { AssetDialog, type AssetRequest } from './asset-dialog';
import {
  ASSET_SORT_FIELDS,
  ASSETS_PAGE_SIZE,
  AssetsTable,
  type AssetSortField,
} from './assets-table';
import { type AssetsToDelete, DeleteAssetsDialog } from './delete-assets-dialog';
import { UploadAssetsDialog } from './upload-assets-dialog';

const TYPES = Object.keys(ASSET_TYPE_LABELS) as AssetType[];
/** How often the list is read again while the matches are being rescanned after an Asset change. */
export const MATCHING_POLL_MS = 3000;
const DEFAULT_SORT: UrlSort<AssetSortField> = { id: 'value', desc: false };

/** "Added 2 Assets, updated 1; 4 unchanged." Only the parts that happened ("Nothing changed." for none). */
export function importSummary(r: AssetImportResult): string {
  const count = (n: number) => `${n} ${n === 1 ? 'Asset' : 'Assets'}`;
  const changed = [
    r.created ? `added ${count(r.created)}` : '',
    r.updated ? `updated ${count(r.updated)}` : '',
  ].filter(Boolean);
  const unchanged = r.unchanged ? `${r.unchanged} unchanged` : '';
  if (!changed.length) {
    return unchanged
      ? `Nothing changed: ${count(r.unchanged)} already as in the file.`
      : 'Nothing changed.';
  }
  const text = changed.join(', ');
  return text[0].toUpperCase() + text.slice(1) + (unchanged ? `; ${unchanged}.` : '.');
}

/**
 * Assets page: what the Organization owns (docs/PRODUCT.md: Asset), one page at a time. Everyone reads them; Analysts
 * and Admins add, edit and delete any Asset, and select rows to delete, silence or unsilence them together. Search
 * (an IP also finds the ranges covering it), filters (type, organization, Label, silenced), sort and page live in
 * the URL.
 */
@Component({
  selector: 'app-assets-page',
  imports: [
    NgIcon,
    HlmButtonImports,
    HlmCardImports,
    ExportButton,
    FilterDialog,
    AssetsTable,
    AssetDialog,
    DeleteAssetsDialog,
    UploadAssetsDialog,
  ],
  providers: [
    provideIcons({ lucideBellOff, lucideBellRing, lucidePlus, lucideTrash2, lucideUpload }),
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section hlmCard class="mx-auto max-w-7xl" aria-labelledby="assets-title">
      <div hlmCardHeader class="flex flex-row flex-wrap items-start justify-between gap-4">
        <div class="space-y-1.5">
          <h2 hlmCardTitle id="assets-title">Assets</h2>
          <p hlmCardDescription aria-live="polite">
            @if (list.isLoading() && !data()) {
              Loading Assets…
            } @else if (hasFilters()) {
              {{ total() }} of {{ allCount() }} Assets
            } @else {
              {{ total() }} {{ total() === 1 ? 'Asset' : 'Assets' }}: what the Organization owns,
              matched against Observables
            }
          </p>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <ui-export-button
            hint="The listed Assets with the current search, filters and sort, in the upload format"
            [busy]="exporting()"
            [disabled]="!total()"
            (export)="exportCsv()"
          />
          <ui-filter-dialog
            title="Filter Assets"
            searchPlaceholder="Value, or an IP to find the ranges covering it…"
            [searchEnabled]="true"
            [fields]="filterFields()"
            [values]="filterValues()"
            [search]="state.q()"
            (applied)="applyFilters($event)"
          />
          @if (canManage()) {
            <button
              hlmBtn
              variant="outline"
              size="sm"
              type="button"
              (click)="uploadDialog().open()"
            >
              <ng-icon name="lucideUpload" aria-hidden="true" />Upload CSV
            </button>
            <button hlmBtn size="sm" type="button" (click)="assetDialog().open()">
              <ng-icon name="lucidePlus" aria-hidden="true" />Add Asset
            </button>
          }
        </div>
      </div>

      <div hlmCardContent class="space-y-3">
        @if (data()?.matchingPending) {
          <p role="status" class="bg-muted/60 rounded-md border px-3 py-2 text-sm">
            Matching Observables against the latest Asset changes. The counts of matching
            Observables follow in a moment.
          </p>
        }
        @if (canManage() && selected().length) {
          <div
            class="bg-muted/50 flex flex-wrap items-center gap-2 rounded-md border px-3 py-2 text-sm"
            role="region"
            aria-label="Selected Assets"
          >
            <span class="me-auto tabular-nums" aria-live="polite"
              >{{ selected().length }} selected</span
            >
            <button
              hlmBtn
              variant="outline"
              size="sm"
              type="button"
              [disabled]="busy()"
              (click)="bulk('silence')"
            >
              <ng-icon name="lucideBellOff" aria-hidden="true" />Silence
            </button>
            <button
              hlmBtn
              variant="outline"
              size="sm"
              type="button"
              [disabled]="busy()"
              (click)="bulk('unsilence')"
            >
              <ng-icon name="lucideBellRing" aria-hidden="true" />Unsilence
            </button>
            <button
              hlmBtn
              variant="outline"
              size="sm"
              type="button"
              [disabled]="busy()"
              (click)="deleteDialog().open({ ids: selected() })"
            >
              <ng-icon name="lucideTrash2" aria-hidden="true" />Delete
            </button>
            <button hlmBtn variant="ghost" size="sm" type="button" (click)="selected.set([])">
              Clear selection
            </button>
          </div>
        }

        @if (list.error()) {
          <div role="alert" class="space-y-2 rounded-md border border-dashed p-4 text-sm">
            <p>The Assets could not be loaded.</p>
            <button hlmBtn variant="outline" size="sm" type="button" (click)="list.reload()">
              Try again
            </button>
          </div>
        } @else {
          <app-assets-table
            [rows]="rows()"
            [total]="total()"
            [sorting]="sorting()"
            [pageIndex]="state.page() - 1"
            [manageable]="canManage()"
            [(selected)]="selected"
            (sortingChange)="setSorting($event)"
            (pageIndexChange)="state.set({ page: $event + 1 })"
            (edit)="assetDialog().open($event)"
            (remove)="deleteDialog().open({ ids: [$event.id], value: $event.value })"
          >
            <span empty>
              @if (hasFilters()) {
                No Assets match these filters.
                <button
                  hlmBtn
                  variant="link"
                  size="sm"
                  type="button"
                  class="px-1"
                  (click)="clearFilters()"
                >
                  Clear filters
                </button>
              } @else if (!list.isLoading()) {
                No Assets yet.
                @if (canManage()) {
                  Add the IPs, ranges and domains the Organization owns, or upload them as CSV.
                }
              }
            </span>
          </app-assets-table>
        }
      </div>
    </section>

    <app-asset-dialog
      [organizations]="organizationNames()"
      [labelSuggestions]="labelSuggestions()"
      (save)="save($event)"
    />
    <app-delete-assets-dialog (confirm)="remove($event)" />
    <app-upload-assets-dialog (upload)="upload($event)" (sample)="downloadSample()" />
  `,
})
export class AssetsPage {
  private readonly api = inject(AssetsApi);
  private readonly queries = inject(QueriesApi);
  protected readonly canManage = inject(AuthService).canCreate;

  protected readonly assetDialog = viewChild.required(AssetDialog);
  protected readonly deleteDialog = viewChild.required(DeleteAssetsDialog);
  protected readonly uploadDialog = viewChild.required(UploadAssetsDialog);

  /** Search, filters, sort and page, kept in the URL. Organization names may contain commas (encoded). */
  protected readonly state = injectUrlState({
    q: textParam(),
    type: listParam<AssetType>(TYPES),
    organization: encodedListParam(),
    label: listParam(),
    silenced: listParam<'true' | 'false'>(['true', 'false']),
    sort: sortParam(ASSET_SORT_FIELDS, DEFAULT_SORT),
    page: pageParam(),
  });

  /** Ids of the selected Assets (kept across pages; cleared after a bulk action). */
  protected readonly selected = signal<readonly string[]>([]);
  protected readonly busy = signal(false);
  protected readonly exporting = signal(false);

  /** The search, filters and sort from the URL, as the list and the export take them. */
  private readonly filterParams = computed(() => {
    const join = (values: readonly string[]) => values.join(',') || undefined;
    const silenced = this.state.silenced();
    const sort = this.state.sort();
    return {
      q: this.state.q().trim() || undefined,
      type: join(this.state.type()),
      organization: this.state.organization().length ? [...this.state.organization()] : undefined,
      label: join(this.state.label()),
      silenced: silenced.length === 1 ? silenced[0] === 'true' : undefined,
      sort: formatSort(sort) === formatSort(DEFAULT_SORT) ? undefined : formatSort(sort),
    };
  });

  /** GET /api/v1/assets with the URL's filters, sort and page. */
  protected readonly list = rxResource({
    params: () => ({
      ...this.filterParams(),
      page: this.state.page(),
      pageSize: ASSETS_PAGE_SIZE,
    }),
    stream: ({ params }) => this.api.list(params),
  });
  protected readonly data = computed(() => (this.list.hasValue() ? this.list.value() : undefined));
  protected readonly rows = computed(() => this.data()?.items ?? []);
  protected readonly total = computed(() => this.data()?.total ?? 0);
  /** All Assets of the Organization (the type facets count every Asset once). */
  protected readonly allCount = computed(() =>
    (this.data()?.facets.types ?? []).reduce((n, f) => n + f.count, 0),
  );
  protected readonly hasFilters = computed(
    () =>
      !!this.state.q().trim() ||
      [
        this.state.type(),
        this.state.organization(),
        this.state.label(),
        this.state.silenced(),
      ].some((values) => values.length > 0),
  );
  protected readonly sorting = computed<SortingState>(() => toSorting(this.state.sort()));

  constructor() {
    // While a rescan is pending, read the list again until the counts follow the latest Asset change.
    effect((onCleanup) => {
      if (!this.data()?.matchingPending) {
        return;
      }
      const timer = setTimeout(() => this.list.reload(), MATCHING_POLL_MS);
      onCleanup(() => clearTimeout(timer));
    });
  }

  /** Labels already used on Queries, so Assets and Queries share them. */
  private readonly queryLabels = rxResource({
    params: () => (this.canManage() ? {} : undefined),
    stream: () =>
      this.queries.list({ pageSize: 1 }).pipe(map((l) => l.facets.labels.map((f) => f.value))),
  });
  protected readonly organizationNames = computed(() =>
    (this.data()?.facets.organizations ?? []).map((f) => f.value),
  );
  protected readonly labelSuggestions = computed(() => {
    const fromQueries = this.queryLabels.hasValue() ? this.queryLabels.value() : [];
    const all = [...(this.data()?.facets.labels ?? []).map((f) => f.value), ...fromQueries];
    return [...new Set(all)].sort((a, b) => a.localeCompare(b));
  });

  private readonly facet = (values: readonly FacetValue[] | undefined): FacetOption[] =>
    (values ?? []).map((v) => ({ value: v.value, label: v.label, count: v.count }));
  protected readonly filterFields = computed<FilterField[]>(() => {
    const f = this.data()?.facets;
    return [
      { key: 'type', label: 'Type', options: this.facet(f?.types) },
      {
        key: 'organization',
        label: 'Organization',
        options: this.facet(f?.organizations),
        searchable: true,
      },
      {
        key: 'label',
        label: 'Label',
        options: this.facet(f?.labels),
        searchable: true,
      },
      { key: 'silenced', label: 'Silenced', options: this.facet(f?.silenced) },
    ];
  });
  protected readonly filterValues = computed(() => ({
    type: [...this.state.type()],
    organization: [...this.state.organization()],
    label: [...this.state.label()],
    silenced: [...this.state.silenced()],
  }));

  protected applyFilters({ values, search }: FilterDialogResult): void {
    this.state.set({
      q: search,
      type: (values['type'] ?? []) as AssetType[],
      organization: values['organization'] ?? [],
      label: values['label'] ?? [],
      silenced: (values['silenced'] ?? []) as ('true' | 'false')[],
    });
  }

  protected clearFilters(): void {
    this.state.set({ q: '', type: [], organization: [], label: [], silenced: [] });
  }

  protected setSorting(sorting: SortingState): void {
    this.state.set({ sort: fromSorting(sorting, ASSET_SORT_FIELDS, DEFAULT_SORT) });
  }

  protected async save(request: AssetRequest): Promise<void> {
    const { id, ...fields } = request;
    try {
      if (id) {
        await this.api.update(id, fields);
      } else {
        await this.api.create(fields);
      }
      this.assetDialog().close();
      this.list.reload();
    } catch (e) {
      this.assetDialog().fail(e as ApiError);
    }
  }

  protected async remove(target: AssetsToDelete): Promise<void> {
    try {
      if (target.ids.length === 1) {
        await this.api.remove(target.ids[0]);
      } else {
        await this.api.bulk('delete', target.ids);
      }
      this.deleteDialog().close();
      this.selected.update((ids) => ids.filter((id) => !target.ids.includes(id)));
      this.list.reload();
    } catch (e) {
      this.deleteDialog().fail(e as ApiError);
    }
  }

  protected async upload(csv: string): Promise<void> {
    try {
      const r = await this.api.importCsv(csv);
      this.uploadDialog().close();
      toast.success(importSummary(r));
      this.list.reload();
    } catch (e) {
      this.uploadDialog().fail(e as ApiError);
    }
  }

  protected exportCsv(): Promise<void> {
    return downloadCsv(this.exporting, () => this.api.exportCsv(this.filterParams()));
  }

  protected async downloadSample(): Promise<void> {
    try {
      saveCsvFile(await this.api.sampleCsv());
    } catch (e) {
      toast.error((e as ApiError).message);
    }
  }

  protected async bulk(action: Exclude<AssetBulk, 'delete'>): Promise<void> {
    this.busy.set(true);
    try {
      const n = await this.api.bulk(action, this.selected());
      toast.success(
        `${action === 'silence' ? 'Silenced' : 'Unsilenced'} ${n} ${n === 1 ? 'Asset' : 'Assets'}.`,
      );
      this.selected.set([]);
      this.list.reload();
    } catch (e) {
      toast.error((e as ApiError).message);
    } finally {
      this.busy.set(false);
    }
  }
}
