import { withComponentInputBinding, withRouterConfig } from '@angular/router';

/**
 * Router features shared by the app and tests:
 * - route params/data bound to component inputs
 * - child routes inherit parent params (Query sub-pages read :queryId)
 */
export const routerFeatures = [
  withComponentInputBinding(),
  withRouterConfig({ paramsInheritanceStrategy: 'always' }),
] as const;
