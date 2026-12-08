import { HttpClient } from '@angular/common/http';
import { inject, Injectable, signal } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { catchError, firstValueFrom, map, type Observable, throwError } from 'rxjs';
import { ApiConfiguration } from '../api/generated/api-configuration';
import { createPasswordSetupLink } from '../api/generated/fn/identity/create-password-setup-link';
import { inviteUser } from '../api/generated/fn/identity/invite-user';
import { listUsers } from '../api/generated/fn/identity/list-users';
import { updateUser } from '../api/generated/fn/identity/update-user';
import { ApiError, toApiError } from './api-error';
import type { InvitedUser } from '../api/generated/models/invited-user';
import type { PasswordSetupLink } from '../api/generated/models/password-setup-link';
import type { Role } from '../api/generated/models/role';
import type { User } from '../api/generated/models/user';
import type { UserList } from '../api/generated/models/user-list';
import type { UserStatus } from '../api/generated/models/user-status';

export type { InvitedUser, PasswordSetupLink, Role, User, UserList, UserStatus };
export { ApiError };

/** Users per page on the Users page. */
export const USERS_PAGE_SIZE = 50;

/**
 * Data access for user management (Admins only, ADR-0010): the user list as a resource that follows `page`,
 * and the actions as promises that reject with ApiError.
 */
@Injectable({ providedIn: 'root' })
export class UsersApi {
  private readonly http = inject(HttpClient);
  private readonly config = inject(ApiConfiguration);

  /** The page shown, starting at 1. */
  readonly page = signal(1);

  /** GET /api/v1/users for `page`; `reload()` after a change. */
  readonly list = rxResource<UserList, number>({
    params: () => this.page(),
    stream: ({ params: page }) =>
      listUsers(this.http, this.config.rootUrl, { page, pageSize: USERS_PAGE_SIZE }).pipe(
        map((r) => r.body),
      ),
  });

  /** Invites a user; the result holds the one-time invitation link (shown once). */
  invite(email: string, displayName: string, role: Role): Promise<InvitedUser> {
    const body = {
      email,
      role,
      ...(displayName.trim() ? { displayName: displayName.trim() } : {}),
    };
    return this.call(inviteUser(this.http, this.config.rootUrl, { body }));
  }

  /** Changes a user's role and/or active flag; 409 for the last active Admin. */
  update(userId: string, change: { role?: Role; active?: boolean }): Promise<User> {
    return this.call(updateUser(this.http, this.config.rootUrl, { userId, body: change }));
  }

  /** A new invitation or password-reset link for a user (earlier unused links stop working). */
  createSetupLink(userId: string): Promise<PasswordSetupLink> {
    return this.call(createPasswordSetupLink(this.http, this.config.rootUrl, { userId }));
  }

  private call<T>(request: Observable<{ body: T }>): Promise<T> {
    return firstValueFrom(
      request.pipe(
        map((r) => r.body),
        catchError((e: unknown) => throwError(() => toApiError(e))),
      ),
    );
  }
}
