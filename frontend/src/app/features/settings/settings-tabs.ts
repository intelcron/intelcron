import { ChangeDetectionStrategy, Component } from '@angular/core';
import { RouterLink, RouterLinkActive } from '@angular/router';

/** Tabs between the Settings pages (Admins only). */
@Component({
  selector: 'app-settings-tabs',
  imports: [RouterLink, RouterLinkActive],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'block' },
  template: `
    <nav aria-label="Settings sections" class="border-b">
      <ul class="-mb-px flex gap-6">
        @for (tab of tabs; track tab.path) {
          <li>
            <a
              [routerLink]="tab.path"
              routerLinkActive
              ariaCurrentWhenActive="page"
              class="text-muted-foreground hover:text-foreground aria-[current=page]:border-primary aria-[current=page]:text-foreground inline-block border-b-2 border-transparent pb-2.5 text-sm font-medium transition-colors"
              >{{ tab.label }}</a
            >
          </li>
        }
      </ul>
    </nav>
  `,
})
export class SettingsTabs {
  protected readonly tabs = [
    { label: 'Users', path: '/settings/users' },
    { label: 'Channels', path: '/settings/channels' },
  ] as const;
}
