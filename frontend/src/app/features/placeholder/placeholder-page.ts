import { ChangeDetectionStrategy, Component, input } from '@angular/core';

/**
 * Temporary page for sections that are not built yet.
 * Receives `heading` and `description` from route data (withComponentInputBinding).
 */
@Component({
  selector: 'app-placeholder-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section class="mx-auto max-w-5xl space-y-2">
      <h2 class="text-2xl font-semibold tracking-tight">{{ heading() }}</h2>
      <p class="text-muted-foreground">{{ description() }}</p>
      <div
        class="text-muted-foreground mt-6 flex h-64 items-center justify-center rounded-lg border border-dashed text-sm"
      >
        Mock content — this section is not built yet.
      </div>
    </section>
  `,
})
export class PlaceholderPage {
  readonly heading = input('');
  readonly description = input('');
}
