import { ChangeDetectionStrategy, Component, computed, inject, model, signal } from '@angular/core';
import { Router } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import {
  lucideArrowLeft,
  lucideCircleAlert,
  lucideInfo,
  lucideLoaderCircle,
  lucideSparkles,
  lucideWandSparkles,
} from '@ng-icons/lucide';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmDialogImports } from '@spartan-ng/helm/dialog';
import { HlmInputImports } from '@spartan-ng/helm/input';
import { HlmLabelImports } from '@spartan-ng/helm/label';
import { HlmSelectImports } from '@spartan-ng/helm/select';
import { HlmSkeletonImports } from '@spartan-ng/helm/skeleton';
import { HlmSwitchImports } from '@spartan-ng/helm/switch';
import { HlmTextareaImports } from '@spartan-ng/helm/textarea';
import { CONNECTOR_LABELS } from '../../mock/query-tree';
import {
  estimateMonthlyCost,
  estimateRunCost,
  formatQuota,
  SCHEDULE_OPTIONS,
} from '../../mock/test-search';
import {
  QUESTION_EXAMPLES,
  type QuestionSuggestion,
  suggestViewFromQuestion,
} from '../../mock/view-from-question';

type Step = 'ask' | 'thinking' | 'review' | 'creating';

/** How long the mock "thinking" takes, so the loading state can be seen. */
const THINKING_MS = 1400;
const CREATING_MS = 900;

/**
 * PROTOTYPE (look and feel only, may be deleted): "Create a Unified view from a question". Ask in plain language,
 * review one suggested Query per Connector (on/off, editable query string, explanation, warnings, confidence, cost
 * or its empty state), refine, then create. Suggestions are mock data (`mock/view-from-question.ts`) and creating
 * saves nothing: it opens an example Unified view.
 */
@Component({
  selector: 'app-view-from-question-dialog',
  imports: [
    NgIcon,
    HlmBadgeImports,
    HlmButtonImports,
    HlmDialogImports,
    HlmInputImports,
    HlmLabelImports,
    HlmSelectImports,
    HlmSkeletonImports,
    HlmSwitchImports,
    HlmTextareaImports,
  ],
  providers: [
    provideIcons({
      lucideArrowLeft,
      lucideCircleAlert,
      lucideInfo,
      lucideLoaderCircle,
      lucideSparkles,
      lucideWandSparkles,
    }),
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hlm-dialog [state]="open() ? 'open' : 'closed'" (closed)="close()">
      <hlm-dialog-content
        *hlmDialogPortal
        class="max-h-[90vh] overflow-y-auto sm:max-w-3xl"
        data-testid="view-from-question"
      >
        <hlm-dialog-header>
          <div class="flex items-center gap-2">
            <ng-icon name="lucideSparkles" class="text-primary" aria-hidden="true" />
            <h3 hlmDialogTitle>Create a Unified view from a question</h3>
            <span hlmBadge variant="outline" class="font-normal">Prototype</span>
          </div>
          <p hlmDialogDescription>
            Describe what you want to monitor. IntelCron suggests a Query per Connector in that
            platform's own syntax; you review and change them before anything is created.
          </p>
        </hlm-dialog-header>

        <p class="sr-only" aria-live="polite">{{ announcement() }}</p>

        @switch (step()) {
          @case ('ask') {
            <form class="space-y-4" (submit)="$event.preventDefault(); suggest()">
              <div class="grid gap-2">
                <label hlmLabel for="question">Your question</label>
                <textarea
                  hlmTextarea
                  id="question"
                  rows="3"
                  class="w-full"
                  placeholder="e.g. Danfoss refrigeration controllers exposed in the Netherlands"
                  [value]="question()"
                  (input)="question.set($any($event.target).value)"
                ></textarea>
              </div>
              <div class="space-y-1.5">
                <p class="text-muted-foreground text-xs">Try an example</p>
                <div class="flex flex-wrap gap-2">
                  @for (example of examples; track example) {
                    <button
                      hlmBtn
                      variant="outline"
                      size="sm"
                      type="button"
                      class="h-auto py-1 text-xs font-normal"
                      (click)="question.set(example)"
                    >
                      {{ example }}
                    </button>
                  }
                </div>
              </div>
              <p class="text-muted-foreground flex items-start gap-1.5 text-xs">
                <ng-icon name="lucideInfo" class="mt-0.5 shrink-0" aria-hidden="true" />
                Only your question is sent to the AI model, never Results, Observables or Assets.
              </p>
              <hlm-dialog-footer>
                <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
                <button hlmBtn type="submit" [disabled]="!question().trim()">
                  <ng-icon name="lucideWandSparkles" aria-hidden="true" />Suggest Queries
                </button>
              </hlm-dialog-footer>
            </form>
          }

          @case ('thinking') {
            <div class="space-y-3" aria-busy="true">
              <p class="text-muted-foreground flex items-center gap-2 text-sm">
                <ng-icon
                  name="lucideLoaderCircle"
                  class="motion-safe:animate-spin"
                  aria-hidden="true"
                />
                Translating your question for each Connector…
              </p>
              @for (i of [1, 2, 3]; track i) {
                <div class="space-y-2 rounded-lg border p-4">
                  <hlm-skeleton class="h-4 w-32" />
                  <hlm-skeleton class="h-9 w-full" />
                  <hlm-skeleton class="h-3 w-2/3" />
                </div>
              }
            </div>
          }

          @case ('creating') {
            <div class="flex items-center gap-2 py-10 text-sm" aria-busy="true">
              <ng-icon
                name="lucideLoaderCircle"
                class="motion-safe:animate-spin"
                aria-hidden="true"
              />
              Creating {{ included().length }} Queries and the Unified view…
            </div>
          }

          @case ('review') {
            <div class="space-y-5">
              <div
                class="bg-muted/50 flex items-start justify-between gap-3 rounded-md px-3 py-2 text-sm"
              >
                <p>
                  <span class="text-muted-foreground">Suggested for:</span> {{ asked() }}
                  @if (refinement()) {
                    <span class="text-muted-foreground"> · refined: {{ refinement() }}</span>
                  }
                </p>
                <button
                  hlmBtn
                  variant="link"
                  size="sm"
                  type="button"
                  class="h-auto shrink-0 px-0"
                  (click)="step.set('ask')"
                >
                  <ng-icon name="lucideArrowLeft" aria-hidden="true" />Edit question
                </button>
              </div>

              <section aria-labelledby="suggested-queries" class="space-y-3">
                <h4 id="suggested-queries" class="text-sm font-medium">Suggested Queries</h4>
                @for (s of suggestions(); track s.connector; let i = $index) {
                  <div
                    class="space-y-2.5 rounded-lg border p-4"
                    [class.opacity-60]="!s.available || !s.include"
                    [attr.data-connector]="s.connector"
                  >
                    <div class="flex items-center justify-between gap-3">
                      <div class="flex items-center gap-2">
                        <span class="text-sm font-medium">{{ connectorLabels[s.connector] }}</span>
                        @if (s.available) {
                          <span
                            hlmBadge
                            [variant]="s.confidence === 'high' ? 'secondary' : 'outline'"
                            class="font-normal"
                            >{{ confidenceLabels[s.confidence] }}</span
                          >
                        } @else {
                          <span hlmBadge variant="outline" class="font-normal">Not available</span>
                        }
                      </div>
                      @if (s.available) {
                        <hlm-switch
                          [checked]="s.include"
                          [aria-label]="'Include ' + connectorLabels[s.connector]"
                          (checkedChange)="setIncluded(i, $event)"
                        />
                      }
                    </div>

                    @if (s.available) {
                      <div class="grid gap-1.5">
                        <label hlmLabel class="sr-only" [for]="'suggested-' + s.connector"
                          >{{ connectorLabels[s.connector] }} query</label
                        >
                        <textarea
                          hlmTextarea
                          rows="2"
                          class="w-full font-mono text-sm"
                          [id]="'suggested-' + s.connector"
                          [value]="s.query"
                          [disabled]="!s.include"
                          (input)="setQuery(i, $any($event.target).value)"
                        ></textarea>
                      </div>
                      <p class="text-muted-foreground text-sm">{{ s.explanation }}</p>
                      @for (w of s.warnings; track w) {
                        <p
                          class="flex items-start gap-1.5 text-xs text-amber-700 dark:text-amber-400"
                        >
                          <ng-icon
                            name="lucideCircleAlert"
                            class="mt-0.5 shrink-0"
                            aria-hidden="true"
                          />
                          {{ w }}
                        </p>
                      }
                      <p class="text-muted-foreground text-xs">
                        @if (s.costKnown) {
                          {{ runCost(s) }} per Run · about {{ monthCost(s) }} per month
                        } @else {
                          <span class="inline-flex items-center gap-1">
                            <ng-icon name="lucideInfo" aria-hidden="true" />Cost estimate not
                            available yet for {{ connectorLabels[s.connector] }}
                          </span>
                        }
                      </p>
                    } @else {
                      <p class="text-muted-foreground text-sm">{{ s.unavailableReason }}</p>
                    }
                  </div>
                }
              </section>

              <form
                class="flex items-end gap-2"
                (submit)="$event.preventDefault(); refine()"
                aria-label="Refine the suggestions"
              >
                <div class="grid flex-1 gap-1.5">
                  <label hlmLabel for="refine" class="text-xs">Refine</label>
                  <input
                    hlmInput
                    id="refine"
                    class="w-full"
                    placeholder="e.g. only port 443, or leave out cloud providers"
                    [value]="refineText()"
                    (input)="refineText.set($any($event.target).value)"
                  />
                </div>
                <button hlmBtn variant="outline" type="submit" [disabled]="!refineText().trim()">
                  <ng-icon name="lucideWandSparkles" aria-hidden="true" />Refine
                </button>
              </form>

              <section aria-labelledby="view-settings" class="space-y-3 border-t pt-4">
                <h4 id="view-settings" class="text-sm font-medium">The Unified view</h4>
                <div class="grid gap-4 sm:grid-cols-2">
                  <div class="grid gap-1.5">
                    <label hlmLabel for="view-name">Name</label>
                    <input
                      hlmInput
                      id="view-name"
                      class="w-full"
                      [value]="name()"
                      (input)="name.set($any($event.target).value)"
                    />
                  </div>
                  <div class="grid gap-1.5">
                    <label hlmLabel for="view-schedule">Schedule of the Queries</label>
                    <hlm-select [value]="schedule()" (valueChange)="schedule.set($any($event))">
                      <hlm-select-trigger buttonId="view-schedule" class="w-full">
                        <hlm-select-value />
                      </hlm-select-trigger>
                      <hlm-select-content *hlmSelectPortal>
                        @for (o of scheduleOptions; track o) {
                          <hlm-select-item [value]="o">{{ o }}</hlm-select-item>
                        }
                      </hlm-select-content>
                    </hlm-select>
                  </div>
                </div>
                <div class="text-muted-foreground flex flex-wrap items-center gap-2 text-xs">
                  Labels
                  @for (l of labels(); track l) {
                    <span hlmBadge variant="secondary" class="font-normal">{{ l }}</span>
                  }
                  · Tracked Observable types: each Connector's defaults · Medium confidence ·
                  TLP:AMBER
                </div>
              </section>

              <div class="bg-muted/50 space-y-1 rounded-md px-3 py-2 text-sm">
                <p>
                  Creates <strong>{{ included().length }}</strong>
                  {{ included().length === 1 ? 'Query' : 'Queries' }} and 1 Unified view.
                </p>
                <p class="text-muted-foreground text-xs">
                  @if (knownMonthly(); as m) {
                    About {{ m }} per month
                  }
                  @if (unknownCost() > 0) {
                    {{ knownMonthly() ? '+' : '' }} {{ unknownCost() }}
                    {{ unknownCost() === 1 ? 'Connector' : 'Connectors' }} without a cost estimate
                  }
                </p>
                @if (included().length < 2) {
                  <p role="alert" class="text-destructive text-xs">
                    A Unified view needs at least 2 Queries: switch on one more.
                  </p>
                }
              </div>

              <hlm-dialog-footer class="items-center">
                <p class="text-muted-foreground mr-auto text-xs">
                  Prototype: nothing is saved; this opens an example view.
                </p>
                <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
                <button
                  hlmBtn
                  type="button"
                  [disabled]="included().length < 2 || !name().trim()"
                  (click)="create()"
                >
                  Create {{ included().length }} Queries and view
                </button>
              </hlm-dialog-footer>
            </div>
          }
        }
      </hlm-dialog-content>
    </hlm-dialog>
  `,
})
export class ViewFromQuestionDialog {
  private readonly router = inject(Router);

  /** Two-way: the page opens it, the dialog closes itself. */
  readonly open = model(false);

  protected readonly examples = QUESTION_EXAMPLES;
  protected readonly connectorLabels = CONNECTOR_LABELS;
  protected readonly scheduleOptions = SCHEDULE_OPTIONS;
  protected readonly confidenceLabels = {
    high: 'Good match',
    medium: 'Check this',
    low: 'Rough match',
  } as const;

  protected readonly step = signal<Step>('ask');
  protected readonly question = signal('');
  protected readonly asked = signal('');
  protected readonly refinement = signal('');
  protected readonly refineText = signal('');
  protected readonly suggestions = signal<QuestionSuggestion[]>([]);
  protected readonly name = signal('');
  protected readonly schedule = signal<string>('Every 6 hours');
  protected readonly labels = signal<string[]>([]);
  protected readonly announcement = signal('');

  protected readonly included = computed(() =>
    this.suggestions().filter((s) => s.available && s.include),
  );
  protected readonly unknownCost = computed(
    () => this.included().filter((s) => !s.costKnown).length,
  );
  protected readonly knownMonthly = computed(() => {
    const known = this.included().filter((s) => s.costKnown);
    if (!known.length) {
      return '';
    }
    const first = estimateMonthlyCost(known[0].connector, this.schedule());
    const amount = known.reduce(
      (n, s) => n + estimateMonthlyCost(s.connector, this.schedule()).amount,
      0,
    );
    return formatQuota({ amount, unit: first.unit });
  });

  protected suggest(): void {
    this.asked.set(this.question().trim());
    this.refinement.set('');
    this.run();
  }

  protected refine(): void {
    this.refinement.set(this.refineText().trim());
    this.refineText.set('');
    this.run();
  }

  /** Mock "thinking", then the suggestions (keeping the user's view name when refining). */
  private run(): void {
    const refining = !!this.refinement();
    this.step.set('thinking');
    this.announcement.set('Suggesting Queries…');
    setTimeout(() => {
      const s = suggestViewFromQuestion(this.asked(), this.refinement());
      this.suggestions.set(s.suggestions);
      if (!refining) {
        this.name.set(s.name);
        this.schedule.set(s.schedule);
      }
      this.labels.set(s.labels);
      this.step.set('review');
      this.announcement.set(
        `${s.suggestions.filter((x) => x.available).length} Connectors suggested. Review them before creating.`,
      );
    }, THINKING_MS);
  }

  protected setIncluded(i: number, include: boolean): void {
    this.suggestions.update((all) => all.map((s, j) => (j === i ? { ...s, include } : s)));
  }

  protected setQuery(i: number, query: string): void {
    this.suggestions.update((all) => all.map((s, j) => (j === i ? { ...s, query } : s)));
  }

  protected runCost(s: QuestionSuggestion): string {
    return formatQuota(estimateRunCost(s.connector));
  }

  protected monthCost(s: QuestionSuggestion): string {
    return formatQuota(estimateMonthlyCost(s.connector, this.schedule()));
  }

  /** Prototype: pretend to create, then open an example Unified view. */
  protected create(): void {
    this.step.set('creating');
    setTimeout(() => {
      this.close();
      void this.router.navigate(['/unified-views', 'v-danfoss-nl']);
    }, CREATING_MS);
  }

  protected close(): void {
    this.open.set(false);
    this.step.set('ask');
  }
}
