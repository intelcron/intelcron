import {
  computed,
  effect,
  inject,
  Injectable,
  linkedSignal,
  signal,
  untracked,
} from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { QueriesApi, type Run } from '../../data-access/queries-api';

/** Run statuses that are still in progress. */
export const ACTIVE_RUN_STATUSES: readonly Run['status'][] = ['queued', 'fetching', 'extracting'];
/** How often the Runs are reloaded while one is in progress (ADR-0009: the UI polls). */
export const RUN_POLL_MS = 2000;

/**
 * The Query shown on the Query page and its Runs, loaded once for the header and every tab (provided by
 * QueryPage). Prototype ids (q-…) load nothing: their tabs use the mock data.
 *
 * While a Run is queued, fetching or extracting, the Runs are reloaded every 2 seconds. When it ends, the Query
 * (next Run) and the Observable data (`dataVersion`) reload once and `announcement` says how it went.
 *
 * The page is reused when moving to another Query (only the route parameter changes), so everything tied to a
 * Query's Runs resets with `queryId`.
 */
@Injectable()
export class QueryContext {
  private readonly api = inject(QueriesApi);

  /** Set by QueryPage from the route. */
  readonly queryId = signal('');
  readonly isMock = computed(() => this.queryId().startsWith('q-'));
  private readonly apiId = computed(() =>
    this.isMock() || !this.queryId() ? undefined : this.queryId(),
  );

  readonly query = rxResource({
    params: () => this.apiId(),
    stream: ({ params }) => this.api.get(params),
  });

  /** The latest 50 Runs, newest first. */
  readonly runList = rxResource({
    params: () => this.apiId(),
    stream: ({ params }) => this.api.runs(params),
  });

  /** A Run just started with Run now, shown before the next reload lists it; cleared for another Query. */
  private readonly started = linkedSignal<string, Run | undefined>({
    source: this.queryId,
    computation: () => undefined,
  });

  private readonly listed = computed<readonly Run[]>(() =>
    this.runList.hasValue() ? (this.runList.value()?.items ?? []) : [],
  );
  readonly runs = computed<readonly Run[]>(() => {
    const started = this.started();
    return started && !this.listed().some((r) => r.id === started.id)
      ? [started, ...this.listed()]
      : this.listed();
  });
  readonly runTotal = computed(
    () =>
      (this.runList.hasValue() ? (this.runList.value()?.total ?? 0) : 0) +
      this.runs().length -
      this.listed().length,
  );
  /** The newest complete Run, if any. */
  readonly lastComplete = computed(() => this.runs().find((r) => r.status === 'succeeded'));
  /** The Run in progress, if any (a Query runs one at a time). */
  readonly activeRun = computed(() =>
    this.runs().find((r) => ACTIVE_RUN_STATUSES.includes(r.status)),
  );
  private readonly activeRunId = computed(() => this.activeRun()?.id);

  /** Bumped when a Run ends, so data derived from Observables reloads once. */
  readonly dataVersion = signal(0);
  /** Polite status text for screen readers (Run started / finished); cleared for another Query. */
  readonly announcement = linkedSignal<string, string>({
    source: this.queryId,
    computation: () => '',
  });

  constructor() {
    // Poll only while a Run is in progress (one interval per active Run).
    effect((onCleanup) => {
      if (!this.activeRunId()) {
        return;
      }
      const timer = setInterval(() => this.runList.reload(), RUN_POLL_MS);
      onCleanup(() => clearInterval(timer));
    });
    // When the active Run ends: reload the Query and the Observable data once, and say how it went. A Run of the
    // previous Query has not ended just because another Query is shown.
    let watched: { queryId: string; runId: string | undefined } | undefined;
    effect(() => {
      const queryId = this.queryId();
      const active = this.activeRunId();
      untracked(() => {
        if (watched?.runId && watched.queryId === queryId && watched.runId !== active) {
          this.finished(watched.runId);
        }
      });
      watched = { queryId, runId: active };
    });
  }

  /** Shows a Run started with Run now right away; polling takes over from there. */
  runStarted(run: Run): void {
    this.started.set(run);
    this.announcement.set('Run queued.');
  }

  private finished(runId: string): void {
    const run = this.runs().find((r) => r.id === runId);
    if (run?.status === 'succeeded') {
      this.announcement.set(
        `Run succeeded: ${run.results} Results, ${run.newObservables} new ${run.newObservables === 1 ? 'Observable' : 'Observables'}.`,
      );
    } else if (run?.status === 'failed') {
      this.announcement.set(`Run failed${run.errorReason ? `: ${run.errorReason}` : '.'}`);
    } else if (run?.status === 'skipped') {
      this.announcement.set(`Run skipped${run.errorReason ? `: ${run.errorReason}` : '.'}`);
    }
    this.query.reload();
    this.dataVersion.update((v) => v + 1);
  }
}
