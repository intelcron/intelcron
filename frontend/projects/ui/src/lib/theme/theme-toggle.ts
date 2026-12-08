import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { ThemeService } from './theme.service';

/** Button that switches between light and dark mode. */
@Component({
  selector: 'ui-theme-toggle',
  imports: [HlmButtonImports],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <button
      hlmBtn
      variant="outline"
      size="sm"
      type="button"
      [attr.aria-pressed]="isDark()"
      (click)="themeService.toggle()"
    >
      Dark mode
    </button>
  `,
})
export class ThemeToggle {
  protected readonly themeService = inject(ThemeService);
  protected readonly isDark = computed(() => this.themeService.theme() === 'dark');
}
