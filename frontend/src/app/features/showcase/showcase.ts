import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideHistory } from '@ng-icons/lucide';
import { toast } from '@spartan-ng/brain/sonner';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmEmptyImports } from '@spartan-ng/helm/empty';
import { HlmToasterImports } from '@spartan-ng/helm/sonner';
import { HlmToggleGroupImports } from '@spartan-ng/helm/toggle-group';
import {
  ExpandableText,
  FacetFilter,
  type FacetOption,
  FilterDialog,
  type FilterDialogResult,
  type FilterField,
  ExportButton,
  InfoTooltip,
  SearchBar,
  type SearchBarResult,
  type SearchScope,
  StatImports,
  ThemeService,
  ThemeToggle,
  type TimeSeries,
  TimeSeriesChart,
  type TimeSpan,
} from 'ui';

/**
 * Living catalogue of the UI library (see docs/ui/COMPONENTS.md).
 * Every library component gets a section here, shown in light and dark mode.
 */
@Component({
  selector: 'app-showcase',
  imports: [
    ThemeToggle,
    HlmButtonImports,
    HlmEmptyImports,
    HlmToasterImports,
    HlmToggleGroupImports,
    NgIcon,
    FacetFilter,
    FilterDialog,
    StatImports,
    ExpandableText,
    ExportButton,
    InfoTooltip,
    SearchBar,
    TimeSeriesChart,
    DatePipe,
  ],
  providers: [provideIcons({ lucideHistory })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <header class="border-b">
      <div class="mx-auto flex max-w-5xl items-center justify-between px-6 py-4">
        <h1 class="text-xl font-semibold">IntelCron UI showcase</h1>
        <ui-theme-toggle />
      </div>
    </header>

    <main class="mx-auto max-w-5xl space-y-10 px-6 py-8">
      <section aria-labelledby="button-heading" class="space-y-4">
        <h2 id="button-heading" class="text-lg font-medium">Button (Spartan helm)</h2>
        <div class="flex flex-wrap gap-3">
          <button hlmBtn type="button">Default</button>
          <button hlmBtn variant="secondary" type="button">Secondary</button>
          <button hlmBtn variant="outline" type="button">Outline</button>
          <button hlmBtn variant="ghost" type="button">Ghost</button>
          <button hlmBtn variant="destructive" type="button">Destructive</button>
          <button hlmBtn variant="link" type="button">Link</button>
          <button hlmBtn type="button" disabled>Disabled</button>
        </div>
      </section>

      <section aria-labelledby="toggle-group-heading" class="space-y-4">
        <h2 id="toggle-group-heading" class="text-lg font-medium">Toggle group (Spartan helm)</h2>
        <p class="text-muted-foreground text-sm">
          One choice of a few (e.g. the Connector on Home); the selected item has a light primary
          tint.
        </p>
        <hlm-toggle-group
          type="single"
          variant="outline"
          size="sm"
          aria-label="Connector"
          [value]="toggleValue()"
          (valueChange)="selectToggle($event)"
        >
          <button hlmToggleGroupItem value="shodan">Shodan</button>
          <button hlmToggleGroupItem value="censys">Censys</button>
          <button hlmToggleGroupItem value="urlscan">urlscan</button>
          <button hlmToggleGroupItem value="virustotal">VirusTotal</button>
        </hlm-toggle-group>
      </section>

      <section aria-labelledby="toast-heading" class="space-y-4">
        <h2 id="toast-heading" class="text-lg font-medium">Toast (Spartan helm, sonner)</h2>
        <button hlmBtn variant="outline" type="button" (click)="showErrorToast()">
          Show an error toast
        </button>
      </section>

      <section aria-labelledby="stat-heading" class="space-y-4">
        <h2 id="stat-heading" class="text-lg font-medium">Stat (key numbers)</h2>
        <ui-stats label="Key numbers example">
          <ui-stat label="Total Observables extracted" value="1,234">across 60 Runs</ui-stat>
          <ui-stat label="New Observables in last Run" value="+3" tone="success"
            >IP, Port/service</ui-stat
          >
          <ui-stat label="Open alerts" value="2" tone="warning">need attention</ui-stat>
          <ui-stat label="Last Run" value="2 hours ago" tone="destructive" />
        </ui-stats>
      </section>

      <section aria-labelledby="chart-heading" class="space-y-4">
        <h2 id="chart-heading" class="text-lg font-medium">TimeSeriesChart</h2>
        <p class="text-muted-foreground text-sm">
          Without a span (a trend card's "All") the axis fits the data: one Run sits in the middle,
          two or three spread evenly. Sparse lines show their points as dots. Drag across a chart to
          pick a span.
        </p>
        <div class="grid gap-4 md:grid-cols-3">
          @for (example of chartExamples; track example.label) {
            <ui-time-series-chart
              [label]="example.label"
              [description]="example.label"
              [series]="example.series"
              [height]="200"
              [selectable]="true"
              (spanSelect)="pickedSpan.set($event)"
            />
          }
        </div>
        <p class="text-sm" aria-live="polite">
          Picked span:
          @if (pickedSpan(); as span) {
            {{ span.min | date: 'd MMM, HH:mm' }} – {{ span.max | date: 'd MMM, HH:mm' }}
          } @else {
            none yet
          }
        </p>
      </section>

      <section aria-labelledby="expandable-heading" class="space-y-4">
        <h2 id="expandable-heading" class="text-lg font-medium">ExpandableText</h2>
        <div class="space-y-3">
          <ui-expandable-text
            class="bg-muted text-muted-foreground w-fit max-w-full rounded-md px-3 py-1.5 text-sm"
            mono
            label="Full query string"
            text="port:502 country:NL"
          />
          <ui-expandable-text
            class="bg-muted text-muted-foreground w-fit max-w-full rounded-md px-3 py-1.5 text-sm"
            mono
            label="Full query string"
            [text]="longQuery"
          />
          <ui-expandable-text
            class="text-sm"
            label="Full description"
            [maxChars]="80"
            text="Plain text, not monospace: collapsed after 80 characters here, so this sentence is cut off and gets a chevron to show the rest of it."
          />
        </div>
      </section>

      <section aria-labelledby="info-tooltip-heading" class="space-y-4">
        <h2 id="info-tooltip-heading" class="text-lg font-medium">InfoTooltip</h2>
        <p class="text-muted-foreground flex items-center gap-2 text-sm">
          Failed Run (hover or Tab to the icon):
          <ui-info-tooltip
            label="Details"
            text="page 3: Shodan is unreachable (5 attempts): dial tcp: i/o timeout"
          />
        </p>
        <p class="text-muted-foreground flex items-center gap-2 text-sm">
          No details (renders nothing): <ui-info-tooltip label="Details" [text]="null" />
        </p>
      </section>

      <section aria-labelledby="export-heading" class="space-y-4">
        <h2 id="export-heading" class="text-lg font-medium">ExportButton</h2>
        <div class="flex flex-wrap items-center gap-3">
          <ui-export-button
            hint="Simulates a 2-second export"
            [busy]="exporting()"
            (export)="simulateExport()"
          />
          <ui-export-button [busy]="true" />
          <ui-export-button [disabled]="true" hint="Nothing to export" />
        </div>
      </section>

      <section aria-labelledby="empty-heading" class="space-y-4">
        <h2 id="empty-heading" class="text-lg font-medium">Empty (helm)</h2>
        <div class="grid gap-4 md:grid-cols-2">
          <div hlmEmpty class="border">
            <div hlmEmptyHeader>
              <div hlmEmptyMedia variant="icon">
                <ng-icon name="lucideHistory" aria-hidden="true" />
              </div>
              <h3 hlmEmptyTitle>No Runs yet</h3>
              <p hlmEmptyDescription>The next Run is queued Nov 28, 06:00 UTC.</p>
            </div>
          </div>
          <div hlmEmpty class="border">
            <div hlmEmptyHeader>
              <h3 hlmEmptyTitle>No Queries yet</h3>
              <p hlmEmptyDescription>Create a Query to start monitoring.</p>
            </div>
            <div hlmEmptyContent>
              <button hlmBtn size="sm" type="button">Create Query</button>
            </div>
          </div>
        </div>
      </section>

      <section aria-labelledby="facet-heading" class="space-y-4">
        <h2 id="facet-heading" class="text-lg font-medium">FacetFilter</h2>
        <div class="flex flex-wrap items-center gap-3">
          <ui-facet-filter label="Connector" [options]="facetOptions" [(selected)]="facetEmpty" />
          <ui-facet-filter
            label="Connector"
            [options]="facetOptions"
            [(selected)]="facetSelected"
          />
          <ui-facet-filter label="Label" [options]="[]" />
          <ui-facet-filter label="Author" [options]="facetOptions" [disabled]="true" />
        </div>
        <p class="text-muted-foreground text-sm">
          Default · with selection ({{ facetSelected().join(', ') }}) · empty options · disabled
        </p>
      </section>

      <section aria-labelledby="filter-dialog-heading" class="space-y-4">
        <h2 id="filter-dialog-heading" class="text-lg font-medium">FilterDialog</h2>
        <div class="flex flex-wrap items-center gap-3">
          <ui-filter-dialog [fields]="filterFields" [searchEnabled]="true" />
          <ui-filter-dialog
            [fields]="filterFields"
            [values]="filterValues"
            [search]="filterSearch"
            (applied)="applyFilters($event)"
          />
        </div>
        <p class="text-muted-foreground text-sm">
          No filters · active filters ({{ filterSummary() }})
        </p>
      </section>

      <section aria-labelledby="search-bar-heading" class="space-y-4">
        <h2 id="search-bar-heading" class="text-lg font-medium">SearchBar</h2>
        <ui-search-bar
          label="Search Observables"
          scopeLabel="Type"
          [scopes]="searchScopes"
          (searched)="lastSearch.set($event)"
        />
        <ui-search-bar
          label="Search Observables (applied)"
          scopeLabel="Type"
          [scopes]="searchScopes"
          scope="domain"
          query="example.org"
        />
        <p class="text-muted-foreground text-sm">
          Default (first scope) · applied scope and query · last search:
          {{ lastSearch() ? lastSearch()?.scope + ' “' + lastSearch()?.query + '”' : 'none' }}
        </p>
      </section>
    </main>
    <hlm-toaster [theme]="theme.theme()" [duration]="8000" closeButton />
  `,
})
export class Showcase {
  protected readonly theme = inject(ThemeService);

  protected readonly exporting = signal(false);
  protected readonly toggleValue = signal('censys');

  /** Keeps one item selected (a single toggle group emits null when the active item is clicked again). */
  protected selectToggle(value: unknown): void {
    if (typeof value === 'string') {
      this.toggleValue.set(value);
    }
  }

  private static readonly chartEnd = Date.UTC(2026, 11, 8, 12);
  protected readonly pickedSpan = signal<TimeSpan | null>(null);
  protected readonly chartExamples = [1, 3, 14].map((runs) => {
    const times = Array.from(
      { length: runs },
      (_, i) => Showcase.chartEnd - i * 12 * 3600_000,
    ).reverse();
    const series: TimeSeries[] = [
      {
        name: 'Results',
        kind: 'area',
        colorToken: '--chart-3',
        data: times.map((t, i) => [t, 120 + ((i * 37) % 50)] as const),
      },
      {
        name: 'New Observables',
        kind: 'bar',
        colorToken: '--chart-2',
        secondaryAxis: true,
        axisName: 'New',
        data: times.map((t, i) => [t, (i * 3) % 5] as const),
      },
    ];
    return { label: `${runs} ${runs === 1 ? 'Run' : 'Runs'}`, series };
  });

  protected simulateExport(): void {
    this.exporting.set(true);
    setTimeout(() => this.exporting.set(false), 2000);
  }

  protected showErrorToast(): void {
    toast.error(
      "This Query's Connector is disabled. An Admin can enable it on the Connectors page.",
    );
  }

  protected readonly searchScopes: SearchScope[] = [
    { value: 'ip', label: 'IP', placeholder: 'IP address, e.g. 198.51.100.7' },
    { value: 'domain', label: 'Domain', placeholder: 'Domain, e.g. example.org' },
    { value: 'url', label: 'URL', placeholder: 'URL, e.g. https://example.org/login' },
  ];
  protected readonly lastSearch = signal<SearchBarResult | null>(null);

  protected readonly longQuery =
    'http.title:"Danfoss" "AK-SM" country:NL\n' +
    'port:80,443,8080 -org:"Example Hosting B.V."\n' +
    'ssl.cert.subject.cn:"*.example.org" has_screenshot:true\n' +
    'before:"2026-12-01" after:"2026-01-01" product:"nginx" version:"1.25.*"';

  protected readonly facetOptions: FacetOption[] = [
    { value: 'shodan', label: 'Shodan', count: 7 },
    { value: 'censys', label: 'Censys', count: 4 },
    { value: 'urlscan', label: 'urlscan', count: 1 },
    { value: 'virustotal', label: 'VirusTotal' },
  ];
  protected readonly facetEmpty = signal<readonly string[]>([]);
  protected readonly facetSelected = signal<readonly string[]>(['shodan', 'censys']);

  protected readonly filterFields: FilterField[] = [
    { key: 'connector', label: 'Connector', options: this.facetOptions },
    {
      key: 'status',
      label: 'Status',
      options: [
        { value: 'active', label: 'Active', count: 11 },
        { value: 'paused', label: 'Paused', count: 2 },
      ],
    },
  ];
  protected filterValues: Record<string, readonly string[]> = { connector: ['shodan'], status: [] };
  protected filterSearch = 'danfoss';
  protected readonly filterSummary = signal('connector: shodan · search: danfoss');

  protected applyFilters({ values, search }: FilterDialogResult): void {
    this.filterValues = { ...values };
    this.filterSearch = search;
    const parts = Object.entries(values)
      .filter(([, v]) => v.length)
      .map(([k, v]) => `${k}: ${v.join(', ')}`);
    this.filterSummary.set(
      [...parts, ...(search ? [`search: ${search}`] : [])].join(' · ') || 'none',
    );
  }
}
