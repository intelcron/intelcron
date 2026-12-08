import { DOCUMENT, Injectable, effect, inject, signal } from '@angular/core';

export type Theme = 'light' | 'dark';

const STORAGE_KEY = 'ic-theme';

/**
 * Holds the active colour theme and applies it as the `dark` class on <html>,
 * which switches the design tokens in tokens.css.
 * Initial value: stored choice, else the OS preference.
 */
@Injectable({ providedIn: 'root' })
export class ThemeService {
  private readonly document = inject(DOCUMENT);
  private readonly window = this.document.defaultView;

  readonly theme = signal<Theme>(this.initialTheme());

  constructor() {
    effect(() => {
      const theme = this.theme();
      this.document.documentElement.classList.toggle('dark', theme === 'dark');
      this.store(theme);
    });
  }

  toggle(): void {
    this.theme.update((t) => (t === 'dark' ? 'light' : 'dark'));
  }

  private initialTheme(): Theme {
    const stored = this.read();
    if (stored === 'light' || stored === 'dark') {
      return stored;
    }
    return this.window?.matchMedia?.('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
  }

  private read(): string | null {
    try {
      return this.window?.localStorage.getItem(STORAGE_KEY) ?? null;
    } catch {
      return null;
    }
  }

  private store(theme: Theme): void {
    try {
      this.window?.localStorage.setItem(STORAGE_KEY, theme);
    } catch {
      // Storage unavailable (private mode, blocked): theme still works for this session.
    }
  }
}
