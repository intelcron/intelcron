import { ChangeDetectionStrategy, Component, input, model } from '@angular/core';
import { HlmToggleGroupImports } from '@spartan-ng/helm/toggle-group';
import { CONNECTOR_LABELS, type ConnectorId } from '../../mock/query-tree';

const CONNECTORS = Object.keys(CONNECTOR_LABELS) as ConnectorId[];

/** Pick one Connector (Shodan, Censys, urlscan, VirusTotal); two-way `value`. Presentational. */
@Component({
  selector: 'app-connector-toggle',
  imports: [HlmToggleGroupImports],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hlm-toggle-group
      type="single"
      variant="outline"
      size="sm"
      class="flex-wrap"
      [attr.aria-labelledby]="labelledBy()"
      [value]="value()"
      (valueChange)="select($event)"
    >
      @for (c of connectors; track c) {
        <button hlmToggleGroupItem [value]="c">{{ labels[c] }}</button>
      }
    </hlm-toggle-group>
  `,
})
export class ConnectorToggle {
  readonly value = model<ConnectorId>('shodan');
  /** Id of the visible label element. */
  readonly labelledBy = input.required<string>();

  protected readonly connectors = CONNECTORS;
  protected readonly labels = CONNECTOR_LABELS;

  protected select(value: unknown): void {
    // A single toggle group emits null when the active item is clicked again; keep a Connector selected.
    if (typeof value === 'string' && (CONNECTORS as string[]).includes(value)) {
      this.value.set(value as ConnectorId);
    }
  }
}
