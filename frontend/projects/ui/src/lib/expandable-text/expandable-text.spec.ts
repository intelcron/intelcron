import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ExpandableText } from './expandable-text';

@Component({
  imports: [ExpandableText],
  template: `<ui-expandable-text
    [text]="text()"
    label="Full query string"
    [maxChars]="20"
    [maxLines]="2"
    mono
  />`,
})
class Host {
  readonly text = signal('short');
}

describe('ExpandableText', () => {
  const setup = async (text: string) => {
    const fixture = TestBed.createComponent(Host);
    fixture.componentInstance.text.set(text);
    await fixture.whenStable();
    const el = fixture.nativeElement as HTMLElement;
    return {
      fixture,
      code: () => el.querySelector('code') as HTMLElement,
      button: () => el.querySelector('button'),
    };
  };

  it('shows short text in full, without a toggle', async () => {
    const { code, button } = await setup('port:502');
    expect(code().textContent).toBe('port:502');
    expect(button()).toBeNull();
  });

  it('collapses text over the character limit and expands and collapses it with the chevron', async () => {
    const long = 'product:"nginx" country:NL org:"Example"';
    const { fixture, code, button } = await setup(long);
    expect(code().textContent).toBe('product:"nginx" coun…');
    const toggle = button();
    expect(toggle?.getAttribute('aria-label')).toBe('Full query string');
    expect(toggle?.getAttribute('aria-expanded')).toBe('false');
    expect(toggle?.getAttribute('aria-controls')).toBe(code().id);

    toggle?.click();
    await fixture.whenStable();
    expect(code().textContent).toBe(long);
    expect(toggle?.getAttribute('aria-expanded')).toBe('true');

    toggle?.click();
    await fixture.whenStable();
    expect(code().textContent).toBe('product:"nginx" coun…');
    expect(toggle?.getAttribute('aria-expanded')).toBe('false');
  });

  it('collapses after the line limit and keeps newlines and whitespace when expanded', async () => {
    const long = 'a\n  b\nc';
    const { fixture, code, button } = await setup(long);
    expect(code().textContent).toBe('a\n  b…');
    expect(code().classList).toContain('whitespace-pre-wrap');
    button()?.click();
    await fixture.whenStable();
    expect(code().textContent).toBe(long);
  });

  it('works with the keyboard: the toggle is a native button', async () => {
    const { button } = await setup('x'.repeat(50));
    expect(button()?.tagName).toBe('BUTTON');
    expect(button()?.getAttribute('type')).toBe('button');
  });
});
