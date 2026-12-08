import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideCircleAlert, lucideInfo } from '@ng-icons/lucide';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmDialogImports } from '@spartan-ng/helm/dialog';
import { OBSERVABLE_TYPE_LABELS, type ObservableType } from '../../mock/query-detail';
import { type PickerQuery, QueryPicker } from './query-picker';

/** A Query that can be added, with the Observable types it counts (its Tracked Observable types). */
export interface ViewCandidate extends PickerQuery {
  types: readonly ObservableType[];
}

/**
 * Add Query dialog for a Unified view: pick Queries that are not members yet (QueryPicker). Explains the
 * backfill rule and warns (does not block) when a picked Query shares no Observable type with the members.
 * Presentational: open state, busy and the server's error in; picked ids out.
 */
@Component({
  selector: 'app-add-view-queries-dialog',
  imports: [NgIcon, HlmButtonImports, HlmDialogImports, QueryPicker],
  providers: [provideIcons({ lucideCircleAlert, lucideInfo })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hlm-dialog [state]="open() ? 'open' : 'closed'" (closed)="onClosed()">
      <hlm-dialog-content *hlmDialogPortal class="sm:max-w-xl">
        <hlm-dialog-header>
          <h3 hlmDialogTitle>Add Queries to {{ viewName() }}</h3>
          <p hlmDialogDescription>
            Pick one or more Queries. Their Observables are merged into this view's de-duplicated
            list.
          </p>
        </hlm-dialog-header>

        <div class="grid gap-3">
          <app-query-picker
            label="Queries you can add"
            idPrefix="add-"
            [queries]="candidates()"
            [(selected)]="selected"
          />

          <p
            class="bg-muted text-muted-foreground flex items-start gap-2 rounded-md px-3 py-2 text-sm"
          >
            <ng-icon name="lucideInfo" class="mt-0.5 shrink-0" aria-hidden="true" />
            <span>
              Existing Observables of added Queries count as already seen, so adding a Query does
              not fire a flood of New hit alerts. Adding costs no quota.
            </span>
          </p>

          @for (q of noSharedType(); track q.id) {
            <p role="status" class="text-warning flex items-start gap-2 text-sm">
              <ng-icon name="lucideCircleAlert" class="mt-0.5 shrink-0" aria-hidden="true" />
              “{{ q.name }}” shares no Observable type with this view ({{ typeList(q) }}), so it
              will not overlap.
            </p>
          }
          @if (error()) {
            <p role="alert" class="text-destructive text-sm">{{ error() }}</p>
          }
        </div>

        <hlm-dialog-footer>
          <button hlmBtn variant="outline" type="button" hlmDialogClose>Cancel</button>
          <button
            hlmBtn
            type="button"
            [disabled]="!selected().length || busy()"
            (click)="confirm()"
          >
            @if (busy()) {
              Adding…
            } @else {
              Add {{ selected().length || '' }} {{ selected().length === 1 ? 'Query' : 'Queries' }}
            }
          </button>
        </hlm-dialog-footer>
      </hlm-dialog-content>
    </hlm-dialog>
  `,
})
export class AddViewQueriesDialog {
  readonly open = input(false);
  readonly viewName = input('');
  /** Queries that are not members yet. */
  readonly candidates = input.required<readonly ViewCandidate[]>();
  /** The Observable types the current members count (for the shared Observable type check). */
  readonly memberTypes = input.required<readonly ObservableType[]>();
  readonly busy = input(false);
  readonly error = input('');
  readonly added = output<string[]>();
  readonly closed = output<void>();
  private readonly picker = viewChild(QueryPicker);

  protected readonly selected = signal<string[]>([]);

  protected readonly noSharedType = computed(() => {
    const members = new Set(this.memberTypes());
    return this.candidates().filter(
      (q) => this.selected().includes(q.id) && !q.types.some((t) => members.has(t)),
    );
  });

  protected typeList(q: ViewCandidate): string {
    return q.types.map((t) => OBSERVABLE_TYPE_LABELS[t]).join(', ');
  }

  protected confirm(): void {
    this.added.emit(this.selected());
  }

  protected onClosed(): void {
    this.picker()?.reset();
    this.selected.set([]);
    this.closed.emit();
  }
}
