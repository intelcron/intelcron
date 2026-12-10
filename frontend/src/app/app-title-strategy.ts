import { inject, Injectable } from '@angular/core';
import { Title } from '@angular/platform-browser';
import { type RouterStateSnapshot, TitleStrategy } from '@angular/router';
import { AuthService } from './data-access/auth';

/**
 * Tab titles "<page> · <app name>": the route's title followed by the instance's own name (INTELCRON_APP_NAME), else
 * IntelCron. Routes set only the page part.
 */
@Injectable({ providedIn: 'root' })
export class AppTitleStrategy extends TitleStrategy {
  private readonly title = inject(Title);
  private readonly auth = inject(AuthService);

  override updateTitle(snapshot: RouterStateSnapshot): void {
    const page = this.buildTitle(snapshot);
    const name = this.auth.appName();
    this.title.setTitle(page ? `${page} · ${name}` : name);
  }
}
