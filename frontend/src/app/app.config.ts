import { provideHttpClient, withFetch, withInterceptors } from '@angular/common/http';
import {
  ApplicationConfig,
  inject,
  provideAppInitializer,
  provideBrowserGlobalErrorListeners,
} from '@angular/core';
import { provideRouter, TitleStrategy } from '@angular/router';
import { provideHlmSidebarConfig } from '@spartan-ng/helm/sidebar';
import { routerFeatures } from './app.router';
import { routes } from './app.routes';
import { AppTitleStrategy } from './app-title-strategy';
import { authInterceptor, AuthService } from './data-access/auth';

export const appConfig: ApplicationConfig = {
  providers: [
    provideBrowserGlobalErrorListeners(),
    provideHttpClient(withFetch(), withInterceptors([authInterceptor])),
    provideRouter(routes, ...routerFeatures),
    { provide: TitleStrategy, useClass: AppTitleStrategy },
    // The instance's name (INTELCRON_APP_NAME) before the first page shows, so the logo never flickers in and out.
    provideAppInitializer(() => inject(AuthService).authConfig()),
    // Wider than Spartan's 16rem default so the "My queries" tree stays readable.
    provideHlmSidebarConfig({ sidebarWidth: '18rem' }),
  ],
};
