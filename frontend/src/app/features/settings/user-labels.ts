import type { Role, User, UserStatus } from '../../data-access/users-api';

/** Roles in the order shown, with what each may do (docs/PRODUCT.md, Users & roles). */
export const ROLE_OPTIONS: readonly { value: Role; label: string; hint: string }[] = [
  {
    value: 'admin',
    label: 'Admin',
    hint: 'Everything, including users, Connectors, API keys and Quota budgets.',
  },
  {
    value: 'analyst',
    label: 'Analyst',
    hint: 'Creates and edits their own Queries and Alert rules, and manages Assets.',
  },
  {
    value: 'viewer',
    label: 'Viewer',
    hint: 'Reads Queries, Results, Observables and Alerts; changes nothing.',
  },
];

export const ROLE_LABELS: Record<Role, string> = {
  admin: 'Admin',
  analyst: 'Analyst',
  viewer: 'Viewer',
};

export const STATUS_LABELS: Record<UserStatus, string> = {
  invited: 'Invited',
  active: 'Active',
  deactivated: 'Deactivated',
};

const METHOD_LABELS: Record<User['signInMethods'][number], string> = {
  password: 'Password',
  sso: 'SSO',
};

/** How a user signs in, for the Users table: "Password", "SSO", "Password, SSO" or "Not yet" (invited). */
export function signInMethodsText(user: User): string {
  return user.signInMethods.length
    ? user.signInMethods.map((m) => METHOD_LABELS[m]).join(', ')
    : 'Not yet';
}
