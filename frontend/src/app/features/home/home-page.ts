import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import {
  lucideArrowRight,
  lucideBellRing,
  lucideFingerprint,
  lucideGauge,
  lucidePlay,
  lucideSearchCode,
} from '@ng-icons/lucide';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { HlmLabelImports } from '@spartan-ng/helm/label';
import { HlmTextareaImports } from '@spartan-ng/helm/textarea';
import { AuthService } from '../../data-access/auth';
import { mockHomeStats } from '../../mock/home-stats';
import { CONNECTOR_LABELS, type ConnectorId } from '../../mock/query-tree';
import { QUERY_EXAMPLES } from '../../mock/test-search';
import { ConnectorToggle } from '../test-search/connector-toggle';
import { TestSearchResultView } from '../test-search/test-search-result';
import { TestSearchState } from '../test-search/test-search-state';

/**
 * Home (after sign-in): a Test search box as the main focus (Connector + query string, estimated
 * quota cost, Run test search / Create Query), and a few key numbers below it.
 */
@Component({
  selector: 'app-home-page',
  imports: [
    RouterLink,
    NgIcon,
    HlmButtonImports,
    HlmCardImports,
    HlmLabelImports,
    HlmTextareaImports,
    ConnectorToggle,
    TestSearchResultView,
  ],
  providers: [
    provideIcons({
      lucideArrowRight,
      lucideBellRing,
      lucideFingerprint,
      lucideGauge,
      lucidePlay,
      lucideSearchCode,
    }),
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="mx-auto max-w-5xl space-y-6">
      <section hlmCard aria-labelledby="test-search-title">
        <div hlmCardHeader>
          <h2 hlmCardTitle id="test-search-title" class="text-xl">
            Hi {{ firstName() }}, what are you looking for?
          </h2>
          <p hlmCardDescription>
            Try a query on a platform before you save it. Test searches use quota but store no
            Results.
          </p>
        </div>
        <div hlmCardContent class="space-y-4">
          <div class="flex flex-wrap items-center gap-3">
            <span hlmLabel id="home-connector-label">Connector</span>
            <app-connector-toggle labelledBy="home-connector-label" [(value)]="connector" />
          </div>
          @if (search.blocker(connector()); as blocker) {
            <p role="status" class="text-warning text-sm">
              {{ blocker.text }}
              @if (blocker.connectorsLink) {
                <a routerLink="/connectors" class="underline underline-offset-4">Connectors</a>.
              }
            </p>
          }

          <div class="grid gap-2">
            <label hlmLabel for="home-query" class="sr-only">Query string</label>
            <textarea
              hlmTextarea
              id="home-query"
              rows="4"
              spellcheck="false"
              autocomplete="off"
              class="min-h-28 font-mono text-sm"
              aria-describedby="home-query-hint"
              [placeholder]="placeholder()"
              [value]="query()"
              (input)="setQuery($event)"
              (keydown.control.enter)="run()"
              (keydown.meta.enter)="run()"
            ></textarea>
            <p id="home-query-hint" class="text-muted-foreground text-xs">
              Use the {{ connectorLabel() }} query syntax. Press Ctrl+Enter (⌘+Enter on Mac) to run.
            </p>
          </div>

          <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
            <p class="flex flex-wrap gap-x-1 text-sm" aria-live="polite">
              <span class="text-muted-foreground">Estimated cost:</span>
              <strong>≈ {{ search.estimate(connector()) }}</strong>
              <span class="text-muted-foreground">(first page of Results)</span>
            </p>
            <div class="flex flex-wrap gap-2">
              <button
                hlmBtn
                type="button"
                [disabled]="!query().trim() || !search.canRun(connector())"
                (click)="run()"
              >
                <ng-icon name="lucidePlay" aria-hidden="true" />Run test search
              </button>
              @if (canCreate()) {
                <a
                  hlmBtn
                  variant="outline"
                  routerLink="/queries/new"
                  [queryParams]="{ connector: connector(), q: query().trim() || null }"
                >
                  Create Query<ng-icon name="lucideArrowRight" aria-hidden="true" />
                </a>
              }
            </div>
          </div>

          @if (search.status() !== 'idle') {
            <app-test-search-result
              [status]="search.status()"
              [result]="search.result()"
              [error]="search.error()"
            />
          }
        </div>
      </section>
    </div>
  `,
})
export class HomePage {
  private readonly auth = inject(AuthService);
  protected readonly canCreate = this.auth.canCreate;
  protected readonly firstName = computed(() => this.auth.user()?.displayName.split(' ')[0] ?? '');
  protected readonly stats = mockHomeStats();
  protected readonly quotaPct = Math.min(
    100,
    Math.round((this.stats.quota.used / this.stats.quota.budget) * 100),
  );

  /** Censys is chosen first. */
  protected readonly connector = signal<ConnectorId>('censys');
  protected readonly query = signal('');
  protected readonly search = new TestSearchState();

  protected readonly placeholder = computed(() => `e.g. ${QUERY_EXAMPLES[this.connector()]}`);
  protected readonly connectorLabel = computed(() => CONNECTOR_LABELS[this.connector()]);

  protected setQuery(event: Event): void {
    this.query.set(event.target instanceof HTMLTextAreaElement ? event.target.value : '');
  }

  protected run(): void {
    if (this.query().trim() && this.search.canRun(this.connector())) {
      void this.search.run(this.connector(), this.query());
    }
  }
}
