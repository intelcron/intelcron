import { DatePipe } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  DOCUMENT,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideCheck, lucideCopy } from '@ng-icons/lucide';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmDialog, HlmDialogImports } from '@spartan-ng/helm/dialog';
import { HlmInputImports } from '@spartan-ng/helm/input';
import { HlmLabelImports } from '@spartan-ng/helm/label';
import type { PasswordSetupLink } from '../../data-access/users-api';

/**
 * Shows a one-time password link once, with a copy button, for the Admin to send on (until email sending
 * lands). `open(link, name)`. Presentational.
 */
@Component({
  selector: 'app-setup-link-dialog',
  imports: [DatePipe, NgIcon, HlmButtonImports, HlmDialogImports, HlmInputImports, HlmLabelImports],
  providers: [provideIcons({ lucideCopy, lucideCheck })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <hlm-dialog>
      <hlm-dialog-content *hlmDialogPortal class="sm:max-w-lg">
        @if (link(); as l) {
          <hlm-dialog-header>
            <h3 hlmDialogTitle>
              {{ l.purpose === 'invite' ? 'Invitation link' : 'Password reset link' }} for
              {{ name() }}
            </h3>
            <p hlmDialogDescription>
              Send this link to {{ name() }} yourself, for example in a direct message. It works
              once, until {{ l.expiresAt | date: 'medium' }}, and is not shown again.
              @if (l.purpose === 'reset') {
                Their earlier links stop working.
              }
            </p>
          </hlm-dialog-header>
          <div class="grid gap-2">
            <label hlmLabel for="setup-link-url">Link</label>
            <div class="flex gap-2">
              <input
                hlmInput
                id="setup-link-url"
                class="min-w-0 flex-1 font-mono text-xs"
                readonly
                [value]="l.url"
                (focus)="select($event)"
              />
              <button hlmBtn variant="outline" type="button" (click)="copy(l.url)">
                <ng-icon [name]="copied() ? 'lucideCheck' : 'lucideCopy'" aria-hidden="true" />
                {{ copied() ? 'Copied' : 'Copy' }}
              </button>
            </div>
            <p class="sr-only" aria-live="polite">
              {{ copied() ? 'Link copied to the clipboard' : '' }}
            </p>
          </div>
          <hlm-dialog-footer>
            <button hlmBtn type="button" hlmDialogClose>Done</button>
          </hlm-dialog-footer>
        }
      </hlm-dialog-content>
    </hlm-dialog>
  `,
})
export class SetupLinkDialog {
  private readonly document = inject(DOCUMENT);
  private readonly dialog = viewChild.required(HlmDialog);

  protected readonly link = signal<PasswordSetupLink | null>(null);
  protected readonly name = signal('');
  protected readonly copied = signal(false);

  open(link: PasswordSetupLink, name: string): void {
    this.link.set(link);
    this.name.set(name);
    this.copied.set(false);
    this.dialog().open();
  }

  protected async copy(url: string): Promise<void> {
    try {
      await this.document.defaultView?.navigator.clipboard.writeText(url);
      this.copied.set(true);
    } catch {
      // No clipboard access: select the text so the Admin can copy it by hand.
      const input = this.document.getElementById('setup-link-url') as HTMLInputElement | null;
      input?.focus();
      input?.select();
    }
  }

  protected select(event: Event): void {
    (event.target as HTMLInputElement).select();
  }
}
