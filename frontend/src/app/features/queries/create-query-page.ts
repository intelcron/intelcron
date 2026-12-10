import { DecimalPipe, DOCUMENT } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  linkedSignal,
  resource,
  signal,
  viewChild,
} from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideCircleAlert, lucideFolderPlus, lucidePlay } from '@ng-icons/lucide';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { HlmInputImports } from '@spartan-ng/helm/input';
import { HlmLabelImports } from '@spartan-ng/helm/label';
import { HlmSelectImports } from '@spartan-ng/helm/select';
import { HlmSwitchImports } from '@spartan-ng/helm/switch';
import { HlmTextareaImports } from '@spartan-ng/helm/textarea';
import { HlmToggleGroupImports } from '@spartan-ng/helm/toggle-group';
import { InfoTooltip } from 'ui';
import { rxResource } from '@angular/core/rxjs-interop';
import { map } from 'rxjs';
import {
  type ApiError,
  type NewQuery,
  QueriesApi,
  type Query,
  type QueryChange,
  type Schedule,
} from '../../data-access/queries-api';
import { CONFIDENCE_OPTIONS, TLP_OPTIONS } from './query-markings';
import { AlertRulesCard } from './alert-rules-card';
import { AlertRulesApi, fromDraft } from '../../data-access/alert-rules-api';
import { AuthService } from '../../data-access/auth';
import { ChannelsApi } from '../../data-access/channels-api';
import { ConnectorsApi, KEY_CHECK_CONNECTORS } from '../../data-access/connectors-api';
import type { AlertRuleDraft } from '../../mock/alert-rules';
import { CONNECTOR_LABELS, type ConnectorId } from '../../mock/query-tree';
import { checkSyntax, QUERY_EXAMPLES, QUOTA_UNITS, SCHEDULE_OPTIONS } from '../../mock/test-search';
import { cronRunsIn, isSpread, nextCronRuns, parseCron } from '../../mock/cron';
import {
  OBSERVABLE_TYPE_LABELS,
  type ObservableType,
  scheduleHours,
} from '../../mock/query-detail';
import { DEFAULT_TRACKED_TYPES, typeList } from '../../mock/tracked-types';
import { ConnectorToggle } from '../test-search/connector-toggle';
import { TestSearchResultView } from '../test-search/test-search-result';
import { TestSearchState } from '../test-search/test-search-state';
import { LabelInput } from './label-input';
import { TrackedTypesField } from './tracked-types-field';
import { folderPaths } from './folder-paths';
import { type NewFolderRequest, NewFolderDialog } from './new-folder-dialog';
import { localUtcTime } from './local-utc-time';
import { PAGE_COST, quotaAmount, quotaEstimate } from './quota-estimate';
import { presetValue, SCHEDULE_PRESETS } from './schedules';

/** Run times in local time with UTC, as "Dec 8, 15:37 (14:37 UTC) · …". */
function runTimes(times: readonly Date[]): string {
  return times.map(localUtcTime).join(' · ');
}

/** Toggle value for a custom CRON Schedule. */
const CUSTOM_SCHEDULE = 'Custom';
/** The most Results one Run may fetch (docs/PRODUCT.md: Max results; the API's maximum). */
const MAX_MAX_RESULTS = 100_000;
/** The longest query string (docs/PRODUCT.md: Query; the API's maximum). */
const MAX_QUERY_LENGTH = 5_000;

/** Preset Schedules in the dropdown, most frequent first, each with its Runs per month (30 days). */
const SCHEDULE_CHOICES = SCHEDULE_PRESETS.map((p) => ({
  label: p.label,
  runsPerMonth: Math.round((30 * 24) / p.hours),
}));

const CONNECTORS = Object.keys(CONNECTOR_LABELS) as ConnectorId[];
const isConnector = (v: string | undefined): v is ConnectorId =>
  !!v && (CONNECTORS as string[]).includes(v);

/**
 * Create Query: name, Connector, query string (with Test search), Schedule, Labels, Folder and
 * start state, with a live quota estimate per Run and per month. Prefilled from `?connector=&q=` (e.g. from Home).
 * Saves through the API with its Alert rules (added after the Query; ones that fail are reported on its Alerts
 * tab), then opens the new Query.
 *
 * Edit Query (`/queries/:queryId/edit`): the same form, prefilled from the Query, saved with PATCH on the version
 * it was loaded at (412 when someone changed it meanwhile). The Connector cannot change: Results and Observables depend
 * on it. A changed query string gets a note: the history then covers both query strings.
 */
@Component({
  selector: 'app-create-query-page',
  imports: [
    DecimalPipe,
    RouterLink,
    NgIcon,
    HlmButtonImports,
    HlmCardImports,
    HlmInputImports,
    HlmLabelImports,
    HlmSelectImports,
    HlmSwitchImports,
    HlmTextareaImports,
    HlmToggleGroupImports,
    InfoTooltip,
    ConnectorToggle,
    TestSearchResultView,
    LabelInput,
    TrackedTypesField,
    NewFolderDialog,
    AlertRulesCard,
  ],
  providers: [provideIcons({ lucideCircleAlert, lucideFolderPlus, lucidePlay })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (editing() && original.error()) {
      <section class="mx-auto max-w-6xl space-y-2">
        <h2 class="text-2xl font-semibold tracking-tight">Query not found</h2>
        <p class="text-muted-foreground">There is no Query with this id in your Organization.</p>
      </section>
    } @else if (editing() && !loaded()) {
      <p class="text-muted-foreground mx-auto max-w-6xl text-sm" aria-live="polite">
        Loading the Query…
      </p>
    } @else {
      <div class="mx-auto max-w-6xl">
        <form
          class="grid gap-6 lg:grid-cols-3"
          novalidate
          (submit)="$event.preventDefault(); submit()"
        >
          <div class="grid h-fit gap-6 lg:col-span-2">
            <section hlmCard aria-labelledby="create-title">
              <div hlmCardHeader>
                <h2 hlmCardTitle id="create-title">{{ editing() ? 'Edit Query' : 'New Query' }}</h2>
                <p hlmCardDescription>
                  @if (editing()) {
                    Changes apply from the next Run.
                  } @else {
                    A saved search on one Connector that runs on a Schedule.
                  }
                </p>
              </div>
              <div hlmCardContent class="grid gap-5">
                <div class="grid gap-2">
                  <label hlmLabel for="query-name">Name</label>
                  <input
                    hlmInput
                    id="query-name"
                    autocomplete="off"
                    placeholder="e.g. Danfoss AK-SM web UI (NL)"
                    [attr.aria-invalid]="showErrors() && !name().trim() ? 'true' : null"
                    [attr.aria-describedby]="
                      showErrors() && !name().trim() ? 'query-name-error' : null
                    "
                    [value]="name()"
                    (input)="name.set(valueOf($event))"
                  />
                  @if (showErrors() && !name().trim()) {
                    <p id="query-name-error" class="text-destructive text-sm">Enter a name.</p>
                  }
                </div>

                <div class="grid gap-2">
                  <label hlmLabel for="query-description"
                    >Description
                    <span class="text-muted-foreground font-normal">(optional)</span></label
                  >
                  <textarea
                    hlmTextarea
                    id="query-description"
                    rows="3"
                    maxlength="2000"
                    aria-describedby="query-description-hint"
                    placeholder="What this Query looks for and why"
                    [value]="description()"
                    (input)="description.set(valueOf($event))"
                  ></textarea>
                  <p id="query-description-hint" class="text-muted-foreground text-xs">
                    Up to 2,000 characters; line breaks are kept.
                  </p>
                </div>

                <div class="grid gap-2">
                  <span hlmLabel id="query-connector-label">Connector</span>
                  @if (editing()) {
                    <p class="text-sm" aria-labelledby="query-connector-label">
                      <span class="font-medium">{{ connectorLabel() }}</span>
                      <span class="text-muted-foreground">
                        · The Connector cannot change: Results and Observables depend on it.</span
                      >
                    </p>
                  } @else {
                    <app-connector-toggle
                      labelledBy="query-connector-label"
                      [(value)]="selectedConnector"
                    />
                  }
                  @if (connectorOff()) {
                    <p role="status" class="text-warning text-sm">
                      {{ connectorLabel() }} is disabled: Test searches are blocked and this Query
                      will not run until it is enabled on
                      <a routerLink="/connectors" class="underline underline-offset-4">Connectors</a
                      >.
                    </p>
                  } @else if (search.blocker(selectedConnector()); as blocker) {
                    <p role="status" class="text-warning text-sm">
                      {{ blocker.text }}
                      @if (blocker.connectorsLink) {
                        <a routerLink="/connectors" class="underline underline-offset-4"
                          >Connectors</a
                        >.
                      }
                    </p>
                  }
                </div>

                <div class="grid gap-2">
                  <label hlmLabel for="query-string">Query string</label>
                  <textarea
                    hlmTextarea
                    id="query-string"
                    rows="4"
                    spellcheck="false"
                    class="font-mono text-sm"
                    [placeholder]="'e.g. ' + example()"
                    [attr.aria-invalid]="queryError() ? 'true' : null"
                    [attr.aria-describedby]="
                      queryError() ? 'query-string-error' : 'query-string-hint'
                    "
                    [value]="query()"
                    (input)="query.set(valueOf($event))"
                    (keydown.control.enter)="test()"
                    (keydown.meta.enter)="test()"
                  ></textarea>
                  @if (queryError(); as error) {
                    <p id="query-string-error" class="text-destructive text-sm">{{ error }}</p>
                  } @else if (queryStringChanged()) {
                    <p id="query-string-hint" role="status" class="text-warning text-xs">
                      Changed query string: earlier Results and trends were for the previous one, so
                      the history before and after this change is not comparable.
                    </p>
                  } @else {
                    <p id="query-string-hint" class="text-muted-foreground text-xs">
                      {{ connectorLabel() }} syntax. Test it first: a Test search costs ≈
                      {{ search.estimate(selectedConnector()) }} and saves nothing.
                    </p>
                  }
                  <div>
                    <button
                      hlmBtn
                      variant="secondary"
                      size="sm"
                      type="button"
                      [disabled]="!query().trim() || !search.canRun(selectedConnector())"
                      (click)="test()"
                    >
                      <ng-icon name="lucidePlay" aria-hidden="true" />Run test search
                    </button>
                  </div>
                  @if (search.status() !== 'idle') {
                    <app-test-search-result
                      [status]="search.status()"
                      [result]="search.result()"
                      [error]="search.error()"
                    />
                  }
                </div>

                <div>
                  <app-tracked-types-field
                    [connector]="selectedConnector()"
                    [value]="tracked()"
                    (valueChange)="setTracked($event)"
                  />
                </div>

                <div class="grid gap-2">
                  <label hlmLabel for="query-schedule">Schedule</label>
                  <hlm-select
                    [value]="schedule()"
                    [itemToString]="scheduleLabel"
                    (valueChange)="setSchedule($event)"
                  >
                    <hlm-select-trigger buttonId="query-schedule" class="w-full">
                      <hlm-select-value />
                    </hlm-select-trigger>
                    <hlm-select-content *hlmSelectPortal>
                      @for (p of scheduleChoices; track p.label) {
                        <hlm-select-item [value]="p.label">
                          <span class="flex-1">{{ p.label }}</span>
                          <span class="text-muted-foreground text-xs tabular-nums"
                            >{{ p.runsPerMonth | number }}/mo</span
                          >
                        </hlm-select-item>
                      }
                      <hlm-select-separator />
                      <hlm-select-item [value]="custom">Custom (CRON)…</hlm-select-item>
                    </hlm-select-content>
                  </hlm-select>
                  @if (isCustom()) {
                    <div class="grid gap-2 pt-1">
                      <div class="flex items-center gap-1">
                        <label hlmLabel for="query-cron"
                          >CRON expression
                          <span class="text-muted-foreground font-normal">(UTC)</span></label
                        >
                        <ui-info-tooltip [text]="cronHelp" label="CRON help" />
                      </div>
                      <input
                        hlmInput
                        id="query-cron"
                        class="font-mono"
                        autocomplete="off"
                        spellcheck="false"
                        placeholder="H H/4 * * *"
                        [attr.aria-invalid]="cronError() ? 'true' : null"
                        [attr.aria-describedby]="
                          cronError() ? 'query-cron-error' : 'query-schedule-hint'
                        "
                        [value]="cron()"
                        (input)="cron.set(valueOf($event))"
                      />
                      @if (cronError(); as error) {
                        <p id="query-cron-error" class="text-destructive text-sm">{{ error }}</p>
                      }
                    </div>
                  }
                  @if (scheduleSummary(); as summary) {
                    <p id="query-schedule-hint" class="text-muted-foreground text-xs">
                      {{ summary }}
                    </p>
                  }
                </div>

                <div class="grid gap-2">
                  <label hlmLabel for="query-labels"
                    >Labels <span class="text-muted-foreground font-normal">(optional)</span></label
                  >
                  <app-label-input
                    inputId="query-labels"
                    [suggestions]="labelSuggestions()"
                    [(value)]="labels"
                  />
                </div>

                <div class="grid gap-2">
                  <label hlmLabel for="query-folder"
                    >Folder <span class="text-muted-foreground font-normal">(optional)</span></label
                  >
                  <hlm-select
                    [value]="folder()"
                    [itemToString]="folderLabel"
                    (valueChange)="setFolder($event)"
                  >
                    <hlm-select-trigger buttonId="query-folder" class="w-full">
                      <hlm-select-value placeholder="No folder" />
                    </hlm-select-trigger>
                    <hlm-select-content *hlmSelectPortal>
                      <hlm-select-item value="">No folder</hlm-select-item>
                      @for (f of folders(); track f.id) {
                        <hlm-select-item [value]="f.id">{{ f.path }}</hlm-select-item>
                      }
                    </hlm-select-content>
                  </hlm-select>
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

                <div class="grid gap-5 sm:grid-cols-2">
                  <div class="grid content-start gap-2">
                    <span hlmLabel id="query-confidence-label">Confidence</span>
                    <hlm-toggle-group
                      type="single"
                      variant="outline"
                      size="sm"
                      aria-labelledby="query-confidence-label"
                      [value]="confidence()"
                      (valueChange)="setConfidence($event)"
                    >
                      @for (c of confidenceOptions; track c.value) {
                        <button hlmToggleGroupItem [value]="c.value">{{ c.label }}</button>
                      }
                    </hlm-toggle-group>
                  </div>
                  <div class="grid content-start gap-2">
                    <label hlmLabel for="query-tlp">TLP marking</label>
                    <hlm-select
                      [value]="tlp()"
                      [itemToString]="tlpText"
                      (valueChange)="setTlp($event)"
                    >
                      <hlm-select-trigger buttonId="query-tlp" class="w-full">
                        <hlm-select-value />
                      </hlm-select-trigger>
                      <hlm-select-content *hlmSelectPortal>
                        @for (t of tlpOptions; track t.value) {
                          <hlm-select-item [value]="t.value">{{ t.label }}</hlm-select-item>
                        }
                      </hlm-select-content>
                    </hlm-select>
                  </div>
                </div>

                <div class="grid gap-2">
                  <label hlmLabel for="query-max-results">Max results per Run</label>
                  <input
                    hlmInput
                    id="query-max-results"
                    type="number"
                    min="1"
                    [max]="maxMaxResults"
                    step="100"
                    class="w-40"
                    aria-describedby="query-max-results-hint"
                    [attr.aria-invalid]="maxResultsError() ? 'true' : null"
                    [value]="maxResults()"
                    (input)="maxResults.set(numberOf($event))"
                  />
                  <p
                    id="query-max-results-hint"
                    class="text-muted-foreground text-xs"
                    [class.text-destructive]="maxResultsError()"
                  >
                    {{
                      maxResultsError() ??
                        'A Run stops after this many Results and is marked capped when there are more. ' +
                          runPages() +
                          ' page' +
                          (runPages() === 1 ? '' : 's') +
                          ' of 100 per Run.'
                    }}
                  </p>
                </div>

                <div class="flex items-center gap-3">
                  <hlm-switch
                    [checked]="active()"
                    aria-labelledby="query-active-label"
                    (checkedChange)="active.set($event)"
                  />
                  <span id="query-active-label" class="text-sm">{{
                    editing()
                      ? 'Active (runs on its Schedule)'
                      : 'Start running right away (Active)'
                  }}</span>
                </div>
              </div>
            </section>
            @if (!editing()) {
              <app-alert-rules-card
                [trackedTypes]="tracked()"
                [channels]="channels()"
                [canManageChannels]="isAdmin()"
                [(value)]="alertRules"
              />
            }
          </div>

          <div class="grid h-fit gap-4 lg:sticky lg:top-20">
            <aside hlmCard aria-labelledby="estimate-title">
              <div hlmCardHeader>
                <h3 hlmCardTitle id="estimate-title">Quota estimate</h3>
                <p hlmCardDescription>
                  Based on {{ runPages() }} page{{ runPages() === 1 ? '' : 's' }} of 100 Results per
                  Run (Max results).
                </p>
              </div>
              <div hlmCardContent class="space-y-3 text-sm" aria-live="polite">
                @let e = estimate();
                <dl class="space-y-2">
                  <div class="flex justify-between gap-4">
                    <dt class="text-muted-foreground">Per Run</dt>
                    <dd class="font-medium">{{ amountText(e.perRun) }}</dd>
                  </div>
                  <div class="flex justify-between gap-4">
                    <dt class="text-muted-foreground">Runs per month</dt>
                    <dd class="font-medium tabular-nums">{{ runsPerMonth() | number }}</dd>
                  </div>
                  @if (e.period === 'day') {
                    <div class="flex justify-between gap-4">
                      <dt class="text-muted-foreground">Runs per day</dt>
                      <dd class="font-medium tabular-nums">
                        ≈ {{ e.runsPerPeriod | number: '1.0-1' }}
                      </dd>
                    </div>
                  }
                  <div class="flex justify-between gap-4 border-t pt-2">
                    <dt class="text-muted-foreground">
                      {{ e.period === 'day' ? 'Per day' : 'Per month' }}
                    </dt>
                    <dd class="font-semibold">{{ amountText(e.perPeriod) }}</dd>
                  </div>
                </dl>
                @if (e.perRun === null) {
                  <p class="text-muted-foreground">
                    {{ connectorLabel() }}'s quota cost is not available yet.
                  </p>
                } @else if (estimateUnlimited()) {
                  <p class="text-muted-foreground flex items-center gap-2">
                    <span class="text-foreground text-lg leading-none" aria-hidden="true">∞</span>
                    Unlimited {{ e.unit.plural }} on this key.
                  </p>
                } @else if (meter(); as m) {
                  <div class="space-y-1.5">
                    <div
                      class="bg-muted h-1.5 overflow-hidden rounded-full"
                      role="progressbar"
                      [attr.aria-label]="m.label"
                      [attr.aria-valuenow]="m.sharePct"
                      aria-valuemin="0"
                      aria-valuemax="100"
                    >
                      <div
                        class="h-full rounded-full"
                        [class]="m.over ? 'bg-warning' : 'bg-primary'"
                        [style.width.%]="m.sharePct"
                      ></div>
                    </div>
                    <p class="text-muted-foreground">{{ m.text }}</p>
                  </div>
                  @if (m.over) {
                    <p class="text-warning flex items-start gap-2">
                      <ng-icon
                        name="lucideCircleAlert"
                        class="mt-0.5 shrink-0"
                        aria-hidden="true"
                      />{{ m.overText }}
                    </p>
                  }
                } @else if (account.isLoading()) {
                  <p class="text-muted-foreground">Reading your {{ connectorLabel() }} usage…</p>
                } @else if (accountUnknown()) {
                  <p class="text-muted-foreground">
                    Your {{ connectorLabel() }} usage could not be read: check the API key on the
                    Connectors page.
                  </p>
                }
              </div>
            </aside>
            @if (saveError(); as message) {
              <p role="alert" class="text-destructive flex items-start gap-2 text-sm">
                <ng-icon name="lucideCircleAlert" class="mt-0.5 shrink-0" aria-hidden="true" />{{
                  message
                }}
              </p>
            }
            <div class="flex justify-end gap-2">
              <a
                hlmBtn
                variant="outline"
                [routerLink]="editing() ? ['/queries', queryId()] : '/queries'"
                >Cancel</a
              >
              <button hlmBtn type="submit" [disabled]="saving() || (editing() && !loaded())">
                @if (editing()) {
                  {{ saving() ? 'Saving…' : 'Save changes' }}
                } @else {
                  {{ saving() ? 'Creating…' : 'Create Query' }}
                }
              </button>
            </div>
          </div>
        </form>
      </div>
    }
    <app-new-folder-dialog (create)="createFolder($event)" />
  `,
})
export class CreateQueryPage {
  private readonly document = inject(DOCUMENT);

  /** Prefill from query params (?connector=shodan&q=…). */
  readonly connector = input<string>();
  readonly q = input<string>();
  /** Route param on `/queries/:queryId/edit`: edit this Query instead of creating one. */
  readonly queryId = input<string>();
  protected readonly editing = computed(() => !!this.queryId());

  protected readonly name = signal('');
  protected readonly description = signal('');
  protected readonly selectedConnector = linkedSignal<ConnectorId>(() => {
    const c = this.connector();
    return isConnector(c) ? c : 'shodan';
  });
  protected readonly query = linkedSignal(() => this.q() ?? '');
  protected readonly schedule = signal<string>('Daily');
  /** Tracked Observable types: Connector defaults, kept when the user changed them and then switches Connector. */
  private readonly trackedCustomized = signal(false);
  protected readonly tracked = linkedSignal<ConnectorId, readonly ObservableType[]>({
    source: () => this.selectedConnector(),
    computation: (connector, previous) =>
      previous && this.trackedCustomized() ? previous.value : DEFAULT_TRACKED_TYPES[connector],
  });
  protected readonly trackedText = computed(() => typeList(this.tracked(), OBSERVABLE_TYPE_LABELS));
  protected readonly labels = signal<readonly string[]>([]);
  protected readonly folder = signal('');
  protected readonly active = signal(true);
  /** Alert rules to add once the Query is created (edit them on the Query's Alerts tab later). */
  protected readonly alertRules = signal<readonly AlertRuleDraft[]>([]);
  private readonly alertRulesApi = inject(AlertRulesApi);
  private readonly channelsApi = inject(ChannelsApi);
  private readonly auth = inject(AuthService);
  protected readonly channels = computed(() =>
    this.channelsApi.list.hasValue() ? (this.channelsApi.list.value() ?? []) : [],
  );
  protected readonly isAdmin = computed(() => this.auth.user()?.role === 'admin');
  protected readonly confidence = signal<Query['confidence']>('medium');
  protected readonly tlp = signal<Query['tlp']>('amber');
  protected readonly confidenceOptions = CONFIDENCE_OPTIONS;
  protected readonly tlpOptions = TLP_OPTIONS;
  protected readonly tlpText = (value: unknown): string =>
    TLP_OPTIONS.find((t) => t.value === value)?.label ?? '';
  protected readonly showErrors = signal(false);
  protected readonly saving = signal(false);
  protected readonly saveError = signal('');
  private readonly api = inject(QueriesApi);
  private readonly connectorsApi = inject(ConnectorsApi);
  private readonly router = inject(Router);
  private readonly folderDialog = viewChild.required(NewFolderDialog);
  protected readonly search = new TestSearchState();

  /** The Query being edited and the version it was loaded at. */
  protected readonly original = rxResource({
    params: () => this.queryId() || undefined,
    stream: ({ params }) => this.api.getVersioned(params),
  });
  /** True once the edited Query has filled the form (it is filled once, not on every reload). */
  protected readonly loaded = signal(false);
  protected readonly queryStringChanged = computed(() => {
    const o = this.original.hasValue() ? this.original.value() : undefined;
    return !!o && this.query().trim() !== o.query.query;
  });

  constructor() {
    effect(() => {
      const o = this.original.hasValue() ? this.original.value() : undefined;
      if (!o || this.loaded()) {
        return;
      }
      const q = o.query;
      this.name.set(q.name);
      this.description.set(q.description);
      this.selectedConnector.set(q.connector);
      this.query.set(q.query);
      if (q.schedule.kind === 'cron') {
        this.schedule.set(CUSTOM_SCHEDULE);
        this.cron.set(q.schedule.value);
      } else {
        this.schedule.set(
          SCHEDULE_PRESETS.find((p) => p.value === q.schedule.value)?.label ?? 'Daily',
        );
      }
      this.trackedCustomized.set(true);
      this.tracked.set(q.trackedTypes);
      this.labels.set(q.labels);
      this.folder.set(q.folderId ?? '');
      this.active.set(q.status === 'active');
      this.maxResults.set(q.maxResults);
      this.confidence.set(q.confidence);
      this.tlp.set(q.tlp);
      this.loaded.set(true);
    });
  }

  /** Organization-wide Folders with their paths (from the shared tree). */
  protected readonly folders = computed(() =>
    folderPaths(this.api.tree.hasValue() ? (this.api.tree.value()?.folders ?? []) : []),
  );
  protected readonly folderLabel = (id: unknown): string =>
    this.folders().find((f) => f.id === id)?.path ?? 'No folder';
  /** Labels already used in the Organization, as suggestions. */
  private readonly labelsInUse = rxResource({
    stream: () =>
      this.api.list({ pageSize: 1 }).pipe(map((l) => l.facets.labels.map((f) => f.value))),
  });
  protected readonly labelSuggestions = computed(() =>
    this.labelsInUse.hasValue() ? (this.labelsInUse.value() ?? []) : [],
  );

  protected readonly connectorLabel = computed(() => CONNECTOR_LABELS[this.selectedConnector()]);
  /** Disabled Connectors (from the API): Test searches are blocked and the Query would not run. */
  protected readonly connectorOff = computed(
    () => this.search.connector(this.selectedConnector())?.enabled === false,
  );
  protected readonly example = computed(() => QUERY_EXAMPLES[this.selectedConnector()]);
  protected readonly custom = CUSTOM_SCHEDULE;
  protected readonly cron = signal('');
  protected readonly isCustom = computed(() => this.schedule() === CUSTOM_SCHEDULE);
  private readonly parsedCron = computed(() => (this.isCustom() ? parseCron(this.cron()) : null));
  /** Shown once something is typed, or after a submit attempt. */
  protected readonly cronError = computed(() => {
    const parsed = this.parsedCron();
    if (!parsed || parsed.ok) return null;
    return this.cron().trim() || this.showErrors()
      ? this.cron().trim()
        ? parsed.error
        : 'Enter a CRON expression.'
      : null;
  });
  protected readonly cronNext = computed(() => {
    const parsed = this.parsedCron();
    return parsed?.ok ? nextCronRuns(parsed.cron, new Date(), 3) : [];
  });
  protected readonly cronNextText = computed(() => runTimes(this.cronNext()));
  /**
   * Presets and CRON expressions with H run at a time picked per Query from its id (ADR-0018): before saving there is
   * no id, so the create form names no times; the edit form asks the server for this Query's next Runs.
   */
  protected readonly spread = computed(() => !this.isCustom() || isSpread(this.cron()));
  private readonly apiSchedule = computed<Schedule>(() =>
    this.isCustom()
      ? { kind: 'cron', value: this.cron().trim() }
      : { kind: 'preset', value: presetValue(this.schedule()) ?? 'daily' },
  );
  private readonly exactNext = resource({
    params: () => {
      const id = this.queryId();
      const valid = !this.isCustom() || !!this.parsedCron()?.ok;
      return id && this.loaded() && this.spread() && valid
        ? { schedule: this.apiSchedule(), id }
        : undefined;
    },
    loader: ({ params }) => this.api.preview(params.schedule, params.id),
  });
  /** One line under the Schedule: Runs per month, and the next Runs where they are known. */
  protected readonly scheduleSummary = computed(() => {
    if (this.isCustom() && !this.parsedCron()?.ok) {
      return '';
    }
    const runs = `≈ ${this.runsPerMonth().toLocaleString('en')} Runs per month`;
    if (!this.spread()) {
      return this.cronNext().length ? `${runs} · next: ${this.cronNextText()}` : runs;
    }
    // A spread Schedule's times are picked per Query (ADR-0018): known only for a saved Query.
    const next = this.exactNext.hasValue() ? (this.exactNext.value()?.nextRuns ?? []) : [];
    return next.length
      ? `${runs} · next: ${runTimes(next.slice(0, 2).map((t) => new Date(t)))}`
      : runs;
  });
  protected readonly scheduleChoices = SCHEDULE_CHOICES;
  protected readonly scheduleLabel = (value: unknown): string =>
    value === CUSTOM_SCHEDULE ? 'Custom (CRON)' : String(value ?? '');
  protected readonly cronHelp =
    'Five fields in UTC: minute, hour, day of month, month, day of week. ' +
    'E.g. 0 6 * * 1-5 runs weekdays at 06:00; H H/4 * * * runs every 4 hours at a minute and hour ' +
    'picked per Query, so Queries do not all run at once. H, H/n, H(a-b) and H(a-b)/n work in every field.';
  protected readonly scheduleText = computed(() =>
    this.isCustom() ? `Custom (${this.cron().trim()})` : this.schedule(),
  );
  /** Max results per Run (docs/PRODUCT.md: Max results); a Run fetches pages of 100. */
  protected readonly maxResults = signal(100);
  protected readonly maxMaxResults = MAX_MAX_RESULTS;
  protected readonly maxResultsError = computed(() => {
    const n = this.maxResults();
    return Number.isInteger(n) && n >= 1 && n <= MAX_MAX_RESULTS
      ? null
      : `Max results is a whole number from 1 to ${MAX_MAX_RESULTS.toLocaleString('en-US')}.`;
  });
  protected readonly runPages = computed(() =>
    Math.max(1, Math.ceil((this.maxResults() || 1) / 100)),
  );
  protected readonly runsPerMonth = computed(() => {
    if (!this.isCustom()) {
      return Math.round((30 * 24) / scheduleHours(this.schedule()));
    }
    const parsed = this.parsedCron();
    return parsed?.ok ? cronRunsIn(parsed.cron, new Date(), 30) : 0;
  });
  /** The platform's usage of the key the Query would use (a key check spends no quota), where its cost is known. */
  protected readonly account = resource({
    params: () => {
      const id = this.selectedConnector();
      return PAGE_COST[id] !== undefined &&
        KEY_CHECK_CONNECTORS.includes(id) &&
        !this.connectorOff()
        ? id
        : undefined;
    },
    loader: ({ params }) => this.connectorsApi.checkKey(params),
  });
  private readonly checkedKey = computed(() =>
    this.account.hasValue() ? this.account.value() : undefined,
  );
  /** The key has no limit (Shodan's corporate plans): the cost is still counted, against ∞. */
  protected readonly estimateUnlimited = computed(() => this.checkedKey()?.unlimited === true);
  protected readonly accountUnknown = computed(
    () => this.account.status() === 'error' || this.checkedKey()?.valid === false,
  );
  /** Quota per Run and per period (a month, or a day for urlscan), against what the platform says is left. */
  protected readonly estimate = computed(() => {
    const id = this.selectedConnector();
    const key = this.checkedKey();
    return quotaEstimate({
      connector: id,
      unit: this.search.connector(id)?.quotaUnit ?? QUOTA_UNITS[id],
      pages: this.runPages(),
      runsPerMonth: this.runsPerMonth(),
      account: key?.valid ? key.quota : undefined,
      balance: key?.valid ? key.balance?.left : undefined,
    });
  });
  protected readonly amountText = (amount: number | null): string =>
    amount === null ? 'Not available yet' : `≈ ${quotaAmount(amount, this.estimate().unit)}`;
  /**
   * The estimate against what the platform reports: the monthly limit (Shodan), the daily limit (urlscan) or the
   * credits left (Censys), with a warning when it does not fit.
   */
  protected readonly meter = computed(() => {
    const e = this.estimate();
    const name = this.connectorLabel();
    const slower = ' Consider a slower Schedule or fewer Max results.';
    const n = (v: number) => v.toLocaleString('en');
    if (e.balance) {
      const b = e.balance;
      return {
        ...b,
        label: `Share of your ${name} credits left`,
        text: `${b.sharePct}% of your ${quotaAmount(b.left, e.unit)} left`,
        overText: `More than the ${quotaAmount(b.left, e.unit)} left.${slower}`,
      };
    }
    const a = e.account;
    if (!a) {
      return undefined;
    }
    return e.period === 'day'
      ? {
          ...a,
          label: `Share of your daily ${name} limit`,
          text: `${a.sharePct}% of your ${quotaAmount(a.limit, e.unit)} a day · ${n(a.used)} used today`,
          overText: `More than the ${quotaAmount(a.limit, e.unit)} ${name} allows a day.${slower}`,
        }
      : {
          ...a,
          label: `Share of your monthly ${name} limit`,
          text: `${a.sharePct}% of your ${quotaAmount(a.limit, e.unit)} a month · ${n(a.left)} left`,
          overText: `More than the ${quotaAmount(a.left, e.unit)} left this month.${slower}`,
        };
  });

  /** Query string error: shown after a submit attempt (empty) or for a syntax problem once typed. */
  protected readonly queryError = computed(() => {
    const q = this.query();
    if (!q.trim()) {
      return this.showErrors() ? 'Enter a query string.' : null;
    }
    if ([...q.trim()].length > MAX_QUERY_LENGTH) {
      return `A query string has at most ${MAX_QUERY_LENGTH.toLocaleString('en-US')} characters.`;
    }
    return checkSyntax(q);
  });

  protected valueOf(event: Event): string {
    const t = event.target;
    return t instanceof HTMLInputElement || t instanceof HTMLTextAreaElement ? t.value : '';
  }

  protected setSchedule(value: unknown): void {
    if (
      typeof value === 'string' &&
      ([...SCHEDULE_OPTIONS, CUSTOM_SCHEDULE] as readonly string[]).includes(value)
    ) {
      this.schedule.set(value);
    }
  }

  protected setConfidence(value: unknown): void {
    const option = CONFIDENCE_OPTIONS.find((c) => c.value === value);
    if (option) {
      this.confidence.set(option.value);
    }
  }

  protected setTlp(value: unknown): void {
    const option = TLP_OPTIONS.find((t) => t.value === value);
    if (option) {
      this.tlp.set(option.value);
    }
  }

  protected setFolder(value: unknown): void {
    this.folder.set(typeof value === 'string' ? value : '');
  }

  protected test(): void {
    if (this.query().trim() && this.search.canRun(this.selectedConnector())) {
      void this.search.run(this.selectedConnector(), this.query());
    }
  }

  protected async submit(): Promise<void> {
    this.showErrors.set(true);
    this.saveError.set('');
    const firstError = !this.name().trim()
      ? 'query-name'
      : this.queryError()
        ? 'query-string'
        : this.cronError()
          ? 'query-cron'
          : this.maxResultsError()
            ? 'query-max-results'
            : null;
    if (firstError) {
      this.document.getElementById(firstError)?.focus();
      return;
    }
    if (this.editing()) {
      await this.save();
      return;
    }
    const query: NewQuery = {
      name: this.name().trim(),
      description: this.description().trim(),
      connector: this.selectedConnector(),
      query: this.query().trim(),
      schedule: this.apiSchedule(),
      trackedTypes: [...this.tracked()],
      labels: [...this.labels()],
      folderId: this.folder() || null,
      status: this.active() ? 'active' : 'paused',
      maxResults: this.maxResults(),
      confidence: this.confidence(),
      tlp: this.tlp(),
    };
    this.saving.set(true);
    try {
      const created = await this.api.create(query);
      const failed = await this.saveAlertRules(created.id);
      await this.router.navigate(
        failed.length ? ['/queries', created.id, 'alerts'] : ['/queries', created.id],
        failed.length ? { queryParams: { rulesFailed: failed.length } } : undefined,
      );
    } catch (e) {
      this.showSaveError(e as ApiError);
    } finally {
      this.saving.set(false);
    }
  }

  /** After creating the Query: its Alert rules, one by one. Returns the ones that were not saved. */
  private async saveAlertRules(queryId: string): Promise<AlertRuleDraft[]> {
    const failed: AlertRuleDraft[] = [];
    for (const rule of this.alertRules()) {
      try {
        await this.alertRulesApi.create(queryId, fromDraft(rule));
      } catch {
        failed.push(rule);
      }
    }
    return failed;
  }

  /** Edit mode: PATCH every field on the version the form was loaded at. */
  private async save(): Promise<void> {
    const o = this.original.hasValue() ? this.original.value() : undefined;
    const id = this.queryId();
    if (!o || !id) {
      return;
    }
    const change: QueryChange = {
      name: this.name().trim(),
      description: this.description().trim(),
      query: this.query().trim(),
      schedule: this.apiSchedule(),
      trackedTypes: [...this.tracked()],
      labels: [...this.labels()],
      folderId: this.folder(),
      status: this.active() ? 'active' : 'paused',
      maxResults: this.maxResults(),
      confidence: this.confidence(),
      tlp: this.tlp(),
    };
    this.saving.set(true);
    try {
      await this.api.update(id, change, o.etag);
      await this.router.navigate(['/queries', id]);
    } catch (e) {
      this.showSaveError(e as ApiError);
    } finally {
      this.saving.set(false);
    }
  }

  private showSaveError(err: ApiError): void {
    this.saveError.set(err.message);
    const field = {
      '/name': 'query-name',
      '/description': 'query-description',
      '/query': 'query-string',
      '/schedule': 'query-cron',
      '/maxResults': 'query-max-results',
    }[err.pointer ?? ''];
    if (field) {
      this.document.getElementById(field)?.focus();
    }
  }

  protected openFolderDialog(): void {
    this.folderDialog().open(this.folders(), this.folder());
  }

  protected async createFolder(request: NewFolderRequest): Promise<void> {
    try {
      const folder = await this.api.createFolder(request.name, request.parentId);
      this.folderDialog().close();
      this.folder.set(folder.id);
    } catch (e) {
      this.folderDialog().fail(e as ApiError);
    }
  }

  protected numberOf(event: Event): number {
    return Number((event.target as HTMLInputElement).value);
  }

  protected setTracked(types: readonly ObservableType[]): void {
    this.trackedCustomized.set(true);
    this.tracked.set(types);
  }
}
