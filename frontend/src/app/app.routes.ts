import { Routes } from '@angular/router';
import { adminGuard, authGuard, guestGuard, notViewerGuard } from './data-access/auth';

export const routes: Routes = [
  {
    path: 'showcase',
    title: 'Showcase',
    loadComponent: () => import('./features/showcase/showcase').then((m) => m.Showcase),
  },
  {
    path: 'sign-in',
    title: 'Sign in',
    canActivate: [guestGuard],
    loadComponent: () => import('./features/auth/sign-in-page').then((m) => m.SignInPage),
  },
  {
    path: 'setup-password',
    title: 'Set your password',
    loadComponent: () =>
      import('./features/auth/setup-password-page').then((m) => m.SetupPasswordPage),
  },
  {
    path: '',
    canActivate: [authGuard],
    loadComponent: () => import('./layout/shell').then((m) => m.Shell),
    children: [
      {
        path: '',
        pathMatch: 'full',
        title: 'Home',
        loadComponent: () => import('./features/home/home-page').then((m) => m.HomePage),
        data: { heading: 'Home' },
      },
      {
        path: 'assets',
        title: 'Assets',
        loadComponent: () => import('./features/assets/assets-page').then((m) => m.AssetsPage),
        data: { heading: 'Assets' },
      },
      {
        path: 'queries',
        title: 'Queries',
        loadComponent: () => import('./features/queries/queries-page').then((m) => m.QueriesPage),
        data: { heading: 'Queries' },
      },
      {
        path: 'queries/new',
        title: 'New Query',
        canActivate: [notViewerGuard],
        loadComponent: () =>
          import('./features/queries/create-query-page').then((m) => m.CreateQueryPage),
        data: { heading: 'New Query' },
      },
      {
        path: 'queries/:queryId/edit',
        title: 'Edit Query',
        loadComponent: () =>
          import('./features/queries/create-query-page').then((m) => m.CreateQueryPage),
        data: { heading: 'Edit Query' },
      },
      {
        path: 'queries/:queryId',
        title: 'Query',
        loadComponent: () => import('./features/queries/query-page').then((m) => m.QueryPage),
        data: { heading: 'Query' },
        children: [
          { path: '', pathMatch: 'full', redirectTo: 'overview' },
          {
            path: 'overview',
            loadComponent: () =>
              import('./features/queries/query-overview').then((m) => m.QueryOverview),
          },
          {
            path: 'observables',
            loadComponent: () =>
              import('./features/queries/query-observables').then((m) => m.QueryObservables),
          },
          {
            path: 'runs',
            loadComponent: () => import('./features/queries/query-runs').then((m) => m.QueryRuns),
          },
          {
            path: 'assets',
            loadComponent: () =>
              import('./features/queries/query-assets').then((m) => m.QueryAssets),
          },
          {
            path: 'alerts',
            loadComponent: () =>
              import('./features/queries/query-alerts').then((m) => m.QueryAlerts),
          },
        ],
      },
      {
        path: 'unified-views',
        title: 'Unified views',
        loadComponent: () =>
          import('./features/unified-views/unified-views-page').then((m) => m.UnifiedViewsPage),
        data: { heading: 'Unified views' },
      },
      {
        path: 'unified-views/new',
        title: 'New Unified view',
        canActivate: [notViewerGuard],
        loadComponent: () =>
          import('./features/unified-views/create-unified-view-page').then(
            (m) => m.CreateUnifiedViewPage,
          ),
        data: { heading: 'New Unified view' },
      },
      {
        path: 'unified-views/:viewId',
        title: 'Unified view',
        loadComponent: () =>
          import('./features/unified-views/unified-view-page').then((m) => m.UnifiedViewPage),
        data: { heading: 'Unified view' },
        children: [
          { path: '', pathMatch: 'full', redirectTo: 'overview' },
          {
            path: 'overview',
            loadComponent: () =>
              import('./features/unified-views/unified-view-overview').then(
                (m) => m.UnifiedViewOverview,
              ),
          },
          {
            path: 'observables',
            loadComponent: () =>
              import('./features/unified-views/unified-view-observables').then(
                (m) => m.UnifiedViewObservables,
              ),
          },
          {
            path: 'queries',
            loadComponent: () =>
              import('./features/unified-views/unified-view-queries').then(
                (m) => m.UnifiedViewQueries,
              ),
          },
          {
            path: 'assets',
            loadComponent: () =>
              import('./features/unified-views/unified-view-assets').then(
                (m) => m.UnifiedViewAssets,
              ),
          },
          {
            path: 'alerts',
            loadComponent: () =>
              import('./features/unified-views/unified-view-alerts').then(
                (m) => m.UnifiedViewAlerts,
              ),
          },
        ],
      },
      {
        path: 'observables',
        title: 'Observables',
        loadComponent: () =>
          import('./features/observables/observables-page').then((m) => m.ObservablesPage),
        data: { heading: 'Observables' },
      },
      {
        path: 'connectors',
        title: 'Connectors',
        canActivate: [notViewerGuard],
        loadComponent: () =>
          import('./features/connectors/connectors-page').then((m) => m.ConnectorsPage),
        data: { heading: 'Connectors' },
      },
      { path: 'settings', pathMatch: 'full', redirectTo: 'settings/users' },
      {
        path: 'settings/users',
        title: 'Users · Settings',
        canActivate: [adminGuard],
        loadComponent: () => import('./features/settings/users-page').then((m) => m.UsersPage),
        data: { heading: 'Settings' },
      },
      {
        path: 'settings/channels',
        title: 'Channels · Settings',
        canActivate: [adminGuard],
        loadComponent: () =>
          import('./features/settings/channels-page').then((m) => m.ChannelsPage),
        data: { heading: 'Settings' },
      },
    ],
  },
  { path: '**', redirectTo: '' },
];
