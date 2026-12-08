import { TestBed } from '@angular/core/testing';
import { ThemeService } from './theme.service';
import { ThemeToggle } from './theme-toggle';

describe('ThemeService', () => {
  beforeEach(() => {
    localStorage.clear();
    document.documentElement.classList.remove('dark');
  });

  it('applies the dark class and stores the choice when toggled', () => {
    const service = TestBed.inject(ThemeService);
    service.theme.set('light');
    TestBed.tick();
    expect(document.documentElement.classList.contains('dark')).toBe(false);

    service.toggle();
    TestBed.tick();
    expect(service.theme()).toBe('dark');
    expect(document.documentElement.classList.contains('dark')).toBe(true);
    expect(localStorage.getItem('ic-theme')).toBe('dark');
  });

  it('restores a stored theme', () => {
    localStorage.setItem('ic-theme', 'dark');
    expect(TestBed.inject(ThemeService).theme()).toBe('dark');
  });
});

describe('ThemeToggle', () => {
  beforeEach(() => localStorage.setItem('ic-theme', 'light'));

  it('exposes pressed state and toggles on click', async () => {
    const fixture = TestBed.createComponent(ThemeToggle);
    await fixture.whenStable();
    const button = (fixture.nativeElement as HTMLElement).querySelector('button');
    expect(button?.getAttribute('aria-pressed')).toBe('false');

    button?.click();
    await fixture.whenStable();
    expect(button?.getAttribute('aria-pressed')).toBe('true');
  });
});
