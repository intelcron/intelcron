import { provideHttpClient, withFetch, withInterceptors } from '@angular/common/http';
import { ApplicationConfig, provideBrowserGlobalErrorListeners } from '@angular/core';
import { provideRouter } from '@angular/router';
import { provideHlmSidebarConfig } from '@spartan-ng/helm/sidebar';
import { routerFeatures } from './app.router';
import { routes } from './app.routes';
import { authInterceptor } from './data-access/auth';

export const appConfig: ApplicationConfig = {
  providers: [
    provideBrowserGlobalErrorListeners(),
    provideHttpClient(withFetch(), withInterceptors([authInterceptor])),
    provideRouter(routes, ...routerFeatures),
    // Wider than Spartan's 16rem default so the "My queries" tree stays readable.
    provideHlmSidebarConfig({ sidebarWidth: '18rem' }),
  ],
};
