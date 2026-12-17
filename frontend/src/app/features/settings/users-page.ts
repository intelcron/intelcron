import { DatePipe } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { Router } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import { lucideEllipsis, lucideUserPlus } from '@ng-icons/lucide';
import { HlmBadgeImports } from '@spartan-ng/helm/badge';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmCardImports } from '@spartan-ng/helm/card';
import { HlmDropdownMenuImports } from '@spartan-ng/helm/dropdown-menu';
import { HlmTableImports } from '@spartan-ng/helm/table';
import { AuthService } from '../../data-access/auth';
import {
  type ApiError,
  type Role,
  type User,
  USERS_PAGE_SIZE,
  UsersApi,
} from '../../data-access/users-api';
import { ChangeRoleDialog } from './change-role-dialog';
import { DeactivateUserDialog } from './deactivate-user-dialog';
import { type InviteRequest, InviteUserDialog } from './invite-user-dialog';
import { injectUrlState, pageParam } from '../../routing/url-state';
import { SettingsTabs } from './settings-tabs';
import { SetupLinkDialog } from './setup-link-dialog';
import { ROLE_LABELS, signInMethodsText, STATUS_LABELS } from './user-labels';

/**
 * Settings → Users (Admins only): list users, invite them with a role, change roles, deactivate and
 * reactivate them and make new invitation or password-reset links (docs/PRODUCT.md, User; ADR-0010).
 */
@Component({
  selector: 'app-users-page',
  imports: [
    DatePipe,
    NgIcon,
    HlmBadgeImports,
    HlmButtonImports,
    HlmCardImports,
    HlmDropdownMenuImports,
    HlmTableImports,
    InviteUserDialog,
    ChangeRoleDialog,
    DeactivateUserDialog,
    SetupLinkDialog,
    SettingsTabs,
  ],
  providers: [provideIcons({ lucideUserPlus, lucideEllipsis })],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <app-settings-tabs class="mb-6" />
    <section hlmCard aria-labelledby="users-title">
      <div hlmCardHeader>
        <h2 hlmCardTitle id="users-title">Users</h2>
        <p hlmCardDescription>
          Who can use {{ appName() }}, and with which role. Users are deactivated, never deleted.
        </p>
        <div hlmCardAction>
          <button hlmBtn size="sm" type="button" (click)="inviteDialog().open()">
            <ng-icon name="lucideUserPlus" aria-hidden="true" />
            Invite user
          </button>
        </div>
      </div>
      <div hlmCardContent class="space-y-4">
        @if (notice(); as message) {
          <p role="status" class="bg-muted/60 rounded-md border px-3 py-2 text-sm">{{ message }}</p>
        }
        @if (actionError(); as message) {
          <p role="alert" class="text-destructive text-sm">{{ message }}</p>
        }
        @if (api.list.error()) {
          <div role="alert" class="space-y-2 rounded-md border border-dashed p-4 text-sm">
            <p>The users could not be loaded.</p>
            <button hlmBtn variant="outline" size="sm" type="button" (click)="api.list.reload()">
              Try again
            </button>
          </div>
        } @else if (!list()) {
          <p class="text-muted-foreground text-sm" aria-live="polite">Loading users…</p>
        } @else {
          <div hlmTableContainer>
            <table hlmTable>
              <caption class="sr-only">
                Users
              </caption>
              <thead hlmTHead>
                <tr hlmTr>
                  <th hlmTh scope="col">Name</th>
                  <th hlmTh scope="col">Role</th>
                  <th hlmTh scope="col">Status</th>
                  <th hlmTh scope="col">Sign-in</th>
                  <th hlmTh scope="col">Added</th>
                  <th hlmTh scope="col"><span class="sr-only">Actions</span></th>
                </tr>
              </thead>
              <tbody hlmTBody>
                @for (user of list()?.items; track user.id) {
                  <tr hlmTr [class.text-muted-foreground]="user.status === 'deactivated'">
                    <td hlmTd>
                      <div class="font-medium">
                        {{ user.displayName }}
                        @if (isSelf(user)) {
                          <span class="text-muted-foreground font-normal">(you)</span>
                        }
                      </div>
                      <div class="text-muted-foreground text-xs">{{ user.email }}</div>
                    </td>
                    <td hlmTd>{{ roleLabels[user.role] }}</td>
                    <td hlmTd>
                      <span
                        hlmBadge
                        variant="outline"
                        [class.text-success]="user.status === 'active'"
                        [class.border-success/40]="user.status === 'active'"
                        [class.text-warning]="user.status === 'invited'"
                        [class.border-warning/40]="user.status === 'invited'"
                        >{{ statusLabels[user.status] }}</span
                      >
                    </td>
                    <td hlmTd class="whitespace-nowrap">{{ signInMethods(user) }}</td>
                    <td hlmTd class="whitespace-nowrap">
                      {{ user.createdAt | date: 'mediumDate' }}
                    </td>
                    <td hlmTd class="text-right">
                      <button
                        hlmBtn
                        variant="ghost"
                        size="icon"
                        type="button"
                        [hlmDropdownMenuTrigger]="menu"
                        align="end"
                        [attr.aria-label]="'Actions for ' + user.displayName"
                      >
                        <ng-icon name="lucideEllipsis" aria-hidden="true" />
                      </button>
                      <!-- Declared per row: the CDK menu trigger keeps its first context, so a shared template
                           with trigger data would show actions for the user's old status. -->
                      <ng-template #menu>
                        <hlm-dropdown-menu class="w-56">
                          @if (user.status !== 'deactivated') {
                            <button
                              hlmDropdownMenuItem
                              type="button"
                              (triggered)="roleDialog().open(user, isSelf(user))"
                            >
                              Change role…
                            </button>
                            <button hlmDropdownMenuItem type="button" (triggered)="newLink(user)">
                              {{
                                user.status === 'invited' ? 'New invitation link' : 'Reset password'
                              }}
                            </button>
                            <hlm-dropdown-menu-separator />
                            <button
                              hlmDropdownMenuItem
                              type="button"
                              class="text-destructive"
                              (triggered)="deactivateDialog().open(user, isSelf(user))"
                            >
                              Deactivate…
                            </button>
                          } @else {
                            <button
                              hlmDropdownMenuItem
                              type="button"
                              (triggered)="reactivate(user)"
                            >
                              Reactivate
                            </button>
                          }
                        </hlm-dropdown-menu>
                      </ng-template>
                    </td>
                  </tr>
                }
              </tbody>
            </table>
          </div>
          @if (pageCount() > 1) {
            <nav aria-label="Users pages" class="flex items-center justify-between gap-2 text-sm">
              <span class="text-muted-foreground">{{ rangeText() }}</span>
              <span class="flex gap-2">
                <button
                  hlmBtn
                  variant="outline"
                  size="sm"
                  type="button"
                  [disabled]="state.page() <= 1"
                  (click)="goTo(state.page() - 1)"
                >
                  Previous
                </button>
                <button
                  hlmBtn
                  variant="outline"
                  size="sm"
                  type="button"
                  [disabled]="state.page() >= pageCount()"
                  (click)="goTo(state.page() + 1)"
                >
                  Next
                </button>
              </span>
            </nav>
          }
        }
      </div>
    </section>

    <app-invite-user-dialog (invite)="invite($event)" />
    <app-change-role-dialog (roleChange)="changeRole($event.user, $event.role)" />
    <app-deactivate-user-dialog (confirm)="deactivate($event)" />
    <app-setup-link-dialog />
  `,
})
export class UsersPage {
  protected readonly api = inject(UsersApi);
  private readonly auth = inject(AuthService);
  /** The 1-based page, kept in the URL; the list follows it. */
  protected readonly state = injectUrlState({ page: pageParam() });
  protected readonly appName = this.auth.appName;
  private readonly router = inject(Router);

  protected readonly inviteDialog = viewChild.required(InviteUserDialog);
  protected readonly roleDialog = viewChild.required(ChangeRoleDialog);
  protected readonly deactivateDialog = viewChild.required(DeactivateUserDialog);
  private readonly linkDialog = viewChild.required(SetupLinkDialog);

  protected readonly roleLabels = ROLE_LABELS;
  protected readonly statusLabels = STATUS_LABELS;
  protected readonly signInMethods = signInMethodsText;
  protected readonly notice = signal('');
  protected readonly actionError = signal('');

  protected readonly list = computed(() =>
    this.api.list.hasValue() ? this.api.list.value() : undefined,
  );
  protected readonly pageCount = computed(() =>
    Math.max(1, Math.ceil((this.list()?.total ?? 0) / USERS_PAGE_SIZE)),
  );
  protected readonly rangeText = computed(() => {
    const l = this.list();
    if (!l) {
      return '';
    }
    const first = (l.page - 1) * l.pageSize + 1;
    return `${first}–${first + l.items.length - 1} of ${l.total} users`;
  });

  protected isSelf(user: User): boolean {
    return user.id === this.auth.user()?.id;
  }

  protected goTo(page: number): void {
    this.state.set({ page });
  }

  constructor() {
    // The list (a shared resource) shows the page from the URL; one past the last shows the last page.
    this.api.page.set(this.state.page());
    effect(() => this.api.page.set(this.state.page()));
    effect(() => {
      const l = this.list();
      if (l && !l.items.length && this.state.page() > this.pageCount()) {
        this.state.set({ page: this.pageCount() }, { replaceUrl: true });
      }
    });
  }

  protected async invite(request: InviteRequest): Promise<void> {
    try {
      const invited = await this.api.invite(request.email, request.displayName, request.role);
      this.inviteDialog().close();
      this.done(`${invited.user.displayName} is invited as ${ROLE_LABELS[invited.user.role]}.`);
      this.linkDialog().open(invited.setupLink, invited.user.displayName);
    } catch (e) {
      this.inviteDialog().fail(e as ApiError);
    }
  }

  protected async changeRole(user: User, role: Role): Promise<void> {
    try {
      await this.api.update(user.id, { role });
      this.roleDialog().close();
      this.afterChange(user, `${user.displayName} is now ${ROLE_LABELS[role]}.`);
    } catch (e) {
      this.roleDialog().fail(e as ApiError);
    }
  }

  protected async deactivate(user: User): Promise<void> {
    try {
      await this.api.update(user.id, { active: false });
      this.deactivateDialog().close();
      this.afterChange(user, `${user.displayName} is deactivated.`);
    } catch (e) {
      this.deactivateDialog().fail(e as ApiError);
    }
  }

  protected async reactivate(user: User): Promise<void> {
    try {
      await this.api.update(user.id, { active: true });
      this.done(`${user.displayName} is active again.`);
    } catch (e) {
      this.fail(e as ApiError);
    }
  }

  protected async newLink(user: User): Promise<void> {
    try {
      const link = await this.api.createSetupLink(user.id);
      this.linkDialog().open(link, user.displayName);
    } catch (e) {
      this.fail(e as ApiError);
    }
  }

  /** A change to your own role or active flag ends your session: sign in again. */
  private afterChange(user: User, message: string): void {
    if (this.isSelf(user)) {
      this.auth.sessionEnded();
      void this.router.navigate(['/sign-in']);
      return;
    }
    this.done(message);
  }

  private done(message: string): void {
    this.actionError.set('');
    this.notice.set(message);
    this.api.list.reload();
  }

  private fail(e: ApiError): void {
    this.notice.set('');
    this.actionError.set(e.message);
  }
}
