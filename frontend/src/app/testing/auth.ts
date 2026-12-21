import {
  HttpResponse,
  type HttpInterceptorFn,
  provideHttpClient,
  withInterceptors,
} from '@angular/common/http';
import { provideHttpClientTesting } from '@angular/common/http/testing';
import type { EnvironmentProviders, Provider } from '@angular/core';
import { of } from 'rxjs';
import { AuthService, type Me } from '../data-access/auth';
import type { QueryList, QueryTree, RunList } from '../data-access/queries-api';
import type { AlertRule } from '../data-access/alert-rules-api';
import type { AlertList } from '../data-access/alerts-api';
import type { Channel, ChannelIntegrations } from '../data-access/channels-api';
import type { QueryEvent } from '../data-access/events-api';
import type { OrgObservableList } from '../data-access/org-observables-api';
import type { QueryObservableList } from '../data-access/query-observables-api';
import type { UnifiedViewList } from '../data-access/unified-views-api';

/** The signed-in user in tests (same person as the prototype's mock user). */
export const TEST_USER: Me = {
  id: '019c1d6e-0000-7000-8000-000000000001',
  email: 'jdoe@example.com',
  displayName: 'Jane Doe',
  role: 'admin',
};

export const EMPTY_QUERY_TREE: QueryTree = { folders: [], queries: [], views: [] };
export const EMPTY_VIEW_LIST: UnifiedViewList = {
  items: [],
  page: 1,
  pageSize: 50,
  total: 0,
  facets: { connectors: [], authors: [] },
};
export const EMPTY_QUERY_LIST: QueryList = {
  items: [],
  page: 1,
  pageSize: 50,
  total: 0,
  facets: { connectors: [], authors: [], labels: [], statuses: [] },
};

export const EMPTY_OBSERVABLE_LIST: QueryObservableList = {
  items: [],
  page: 1,
  pageSize: 25,
  total: 0,
  falsePositives: 0,
  assetMatches: 0,
  facets: { types: [], lastSeen: [] },
};
export const EMPTY_ORG_OBSERVABLE_LIST: OrgObservableList = {
  items: [],
  page: 1,
  pageSize: 50,
  total: 0,
  falsePositives: 0,
  assetMatches: 0,
  facets: { types: [], connectors: [], found: [], lastSeen: [], labels: [] },
};
export const EMPTY_RUN_LIST: RunList = { items: [], page: 1, pageSize: 50, total: 0 };
/** A Query without Alerts. */
export const NO_ALERTS: AlertList = { items: [], page: 1, pageSize: 25, total: 0, open: 0 };
/** No mail server and no bot tokens yet; tokens can be stored. */
export const NO_INTEGRATIONS: ChannelIntegrations = {
  email: { configured: false, from: null },
  slack: { source: 'none', envVar: 'SLACK_BOT_TOKEN', serverUrl: null },
  mattermost: { source: 'none', envVar: 'MATTERMOST_BOT_TOKEN', serverUrl: null },
  tokenStorage: true,
};

/** Canned answers for the Queries API; `'backend'` leaves those requests to HttpTestingController. */
export interface QueriesAnswers {
  queryTree?: QueryTree | 'backend';
  queryList?: QueryList | 'backend';
  unifiedViews?: UnifiedViewList | 'backend';
  /** Every Query's GET …/runs (default: no Runs). */
  runs?: RunList | 'backend';
  /** Every Query's GET …/observables (default: no Observables). */
  observables?: QueryObservableList | 'backend';
  /** GET /api/v1/observables, the Observables overview (default: no Observables). */
  orgObservables?: OrgObservableList | 'backend';
  /** GET /api/v1/channels (default: none). */
  channels?: Channel[] | 'backend';
  /** GET /api/v1/channel-integrations (default: nothing set up, tokens can be stored). */
  channelIntegrations?: ChannelIntegrations | 'backend';
  /** Every Query's GET …/alert-rules (default: none). */
  alertRules?: AlertRule[] | 'backend';
  /** Every Query's GET …/alerts (default: none). */
  alerts?: AlertList | 'backend';
  /** Every Query's GET …/events (default: none). */
  events?: QueryEvent[] | 'backend';
}

/**
 * Answers GET /api/v1/query-tree (the sidebar on every signed-in page), GET /api/v1/queries (the Queries
 * page, Create Query's Label suggestions) and a Query's GET …/runs with empty data unless given, so tests that are not about them need
 * not answer them. Other requests go to the testing backend as usual.
 */
export function answerQueriesApi(answers: QueriesAnswers = {}): HttpInterceptorFn {
  return (req, next) => {
    const path = req.url.split('?')[0];
    if (
      req.method === 'GET' &&
      path.endsWith('/api/v1/query-tree') &&
      answers.queryTree !== 'backend'
    ) {
      return of(new HttpResponse({ status: 200, body: answers.queryTree ?? EMPTY_QUERY_TREE }));
    }
    if (
      req.method === 'GET' &&
      path.endsWith('/api/v1/queries') &&
      answers.queryList !== 'backend'
    ) {
      return of(new HttpResponse({ status: 200, body: answers.queryList ?? EMPTY_QUERY_LIST }));
    }
    if (
      req.method === 'GET' &&
      /\/api\/v1\/queries\/[^/]+\/runs$/.test(path) &&
      answers.runs !== 'backend'
    ) {
      return of(new HttpResponse({ status: 200, body: answers.runs ?? EMPTY_RUN_LIST }));
    }
    if (
      req.method === 'GET' &&
      /\/api\/v1\/queries\/[^/]+\/observables$/.test(path) &&
      answers.observables !== 'backend'
    ) {
      return of(
        new HttpResponse({ status: 200, body: answers.observables ?? EMPTY_OBSERVABLE_LIST }),
      );
    }
    if (
      req.method === 'GET' &&
      path.endsWith('/api/v1/channel-integrations') &&
      answers.channelIntegrations !== 'backend'
    ) {
      return of(
        new HttpResponse({ status: 200, body: answers.channelIntegrations ?? NO_INTEGRATIONS }),
      );
    }
    if (
      req.method === 'GET' &&
      path.endsWith('/api/v1/channels') &&
      answers.channels !== 'backend'
    ) {
      return of(new HttpResponse({ status: 200, body: { items: answers.channels ?? [] } }));
    }
    if (
      req.method === 'GET' &&
      /\/api\/v1\/queries\/[^/]+\/alerts$/.test(path) &&
      answers.alerts !== 'backend'
    ) {
      return of(new HttpResponse({ status: 200, body: answers.alerts ?? NO_ALERTS }));
    }
    if (
      req.method === 'GET' &&
      /\/api\/v1\/queries\/[^/]+\/alert-rules$/.test(path) &&
      answers.alertRules !== 'backend'
    ) {
      return of(new HttpResponse({ status: 200, body: { items: answers.alertRules ?? [] } }));
    }
    if (
      req.method === 'GET' &&
      /\/api\/v1\/queries\/[^/]+\/events$/.test(path) &&
      answers.events !== 'backend'
    ) {
      return of(new HttpResponse({ status: 200, body: { items: answers.events ?? [] } }));
    }
    if (
      req.method === 'GET' &&
      path.endsWith('/api/v1/unified-views') &&
      answers.unifiedViews !== 'backend'
    ) {
      return of(new HttpResponse({ status: 200, body: answers.unifiedViews ?? EMPTY_VIEW_LIST }));
    }
    if (
      req.method === 'GET' &&
      path.endsWith('/api/v1/observables') &&
      answers.orgObservables !== 'backend'
    ) {
      return of(
        new HttpResponse({
          status: 200,
          body: answers.orgObservables ?? EMPTY_ORG_OBSERVABLE_LIST,
        }),
      );
    }
    return next(req);
  };
}

/** Kept for the auth tests: answers only the defaults. */
export const answerQueryTree = (): HttpInterceptorFn => answerQueriesApi();

/**
 * Providers for a signed-in test: HttpClient (testing backend), an AuthService that knows the user, and
 * answers for the Queries API (see answerQueriesApi).
 */
export function provideSignedIn(
  user: Me = TEST_USER,
  answers: QueriesAnswers = {},
): (Provider | EnvironmentProviders)[] {
  return [
    provideHttpClient(withInterceptors([answerQueriesApi(answers)])),
    provideHttpClientTesting(),
    {
      provide: AuthService,
      useFactory: () => {
        const auth = new AuthService();
        auth.setUser(user);
        return auth;
      },
    },
  ];
}
