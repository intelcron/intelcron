import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import {
  ActivatedRoute,
  NavigationEnd,
  Router,
  RouterLink,
  RouterLinkActive,
  RouterOutlet,
} from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import {
  lucideBuilding2,
  lucideChevronDown,
  lucideCirclePlus,
  lucideFingerprint,
  lucideHouse,
  lucideLogOut,
  lucideMoon,
  lucidePlug,
  lucideLayers,
  lucideSearchCode,
  lucideSettings,
  lucideSun,
} from '@ng-icons/lucide';
import { HlmAvatarImports } from '@spartan-ng/helm/avatar';
import { HlmButtonImports } from '@spartan-ng/helm/button';
import { HlmDropdownMenuImports } from '@spartan-ng/helm/dropdown-menu';
import { HlmSeparatorImports } from '@spartan-ng/helm/separator';
import { HlmSidebarImports } from '@spartan-ng/helm/sidebar';
import { filter, map } from 'rxjs';
import { HlmToasterImports } from '@spartan-ng/helm/sonner';
import { ThemeService } from 'ui';
import { AuthService } from '../data-access/auth';
import { MyQueriesTree } from './my-queries-tree';

interface NavItem {
  label: string;
  path: string;
  icon: string;
  /** Hidden for Viewers, who do not search (docs/PRODUCT.md, API key). */
  notForViewers?: boolean;
}

/** Glossary terms (docs/PRODUCT.md) are leading for menu labels. */
const NAV_ITEMS: readonly NavItem[] = [
  { label: 'Home', path: '/', icon: 'lucideHouse' },
  { label: 'Queries', path: '/queries', icon: 'lucideSearchCode' },
  { label: 'Unified views', path: '/unified-views', icon: 'lucideLayers' },
  { label: 'Observables', path: '/observables', icon: 'lucideFingerprint' },
  { label: 'Assets', path: '/assets', icon: 'lucideBuilding2' },
  { label: 'Connectors', path: '/connectors', icon: 'lucidePlug', notForViewers: true },
];

/**
 * Application shell: collapsible side navigation + top bar with user menu, and the toaster for every page in it
 * (raise a toast with `toast.error(…)` from `@spartan-ng/brain/sonner`; errors stay 8 seconds and can be closed).
 * Composed directly from Spartan helm primitives (ADR-0002); no wrapper components.
 */
@Component({
  selector: 'app-shell',
  imports: [
    RouterOutlet,
    RouterLink,
    RouterLinkActive,
    NgIcon,
    HlmSidebarImports,
    HlmDropdownMenuImports,
    HlmToasterImports,
    HlmAvatarImports,
    HlmButtonImports,
    HlmSeparatorImports,
    MyQueriesTree,
  ],
  providers: [
    provideIcons({
      lucideLayers,
      lucideSearchCode,
      lucideFingerprint,
      lucideHouse,
      lucidePlug,
      lucideBuilding2,
      lucideChevronDown,
      lucideCirclePlus,
      lucideSettings,
      lucideMoon,
      lucideSun,
      lucideLogOut,
    }),
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div hlmSidebarWrapper>
      <hlm-sidebar collapsible="icon" srOnlySheetTitle="Navigation">
        <hlm-sidebar-header>
          <div class="flex items-center justify-between gap-2">
            <a
              routerLink="/"
              class="text-sidebar-foreground flex h-8 min-w-0 items-center gap-2 rounded-md px-2 text-lg font-semibold tracking-tight"
              [attr.aria-label]="appName() + ' home'"
            >
              @if (customAppName(); as name) {
                <!-- The instance's own name has no logo: its first letter stands in while the sidebar is icons only. -->
                <span
                  class="bg-sidebar-primary text-sidebar-primary-foreground hidden size-7 shrink-0 items-center justify-center rounded-md text-sm group-data-[collapsible=icon]:flex"
                  aria-hidden="true"
                  >{{ name.charAt(0).toUpperCase() }}</span
                >
              } @else {
                <img
                  src="logo.png"
                  alt=""
                  class="size-7 shrink-0 rounded-md"
                  width="28"
                  height="28"
                />
              }
              <span class="truncate group-data-[collapsible=icon]:hidden" [title]="appName()">{{
                appName()
              }}</span>
            </a>
            <!-- Subtle shortcut (not primary colour) so it does not keep pulling focus. -->
            @if (canCreate()) {
              <a
                routerLink="/queries/new"
                class="text-sidebar-foreground/50 hover:text-sidebar-foreground hover:bg-sidebar-accent focus-visible:ring-sidebar-ring inline-flex size-8 shrink-0 items-center justify-center rounded-full transition-colors focus-visible:ring-2 focus-visible:outline-none group-data-[collapsible=icon]:hidden"
                aria-label="Create Query"
                title="Create Query"
              >
                <ng-icon name="lucideCirclePlus" size="20" aria-hidden="true" />
              </a>
            }
          </div>
        </hlm-sidebar-header>

        <hlm-sidebar-content>
          <nav hlmSidebarGroup aria-label="Main">
            <div hlmSidebarGroupContent>
              <ul hlmSidebarMenu>
                @for (item of navItems(); track item.path) {
                  <li hlmSidebarMenuItem>
                    <a
                      hlmSidebarMenuButton
                      [routerLink]="item.path"
                      routerLinkActive
                      [routerLinkActiveOptions]="{ exact: item.path === '/' }"
                      ariaCurrentWhenActive="page"
                      #rla="routerLinkActive"
                      [isActive]="rla.isActive"
                      [tooltip]="item.label"
                    >
                      <ng-icon [name]="item.icon" aria-hidden="true" />
                      <span>{{ item.label }}</span>
                    </a>
                  </li>
                }
              </ul>
            </div>
          </nav>
          <app-my-queries-tree />
        </hlm-sidebar-content>
      </hlm-sidebar>

      <main hlmSidebarInset class="min-w-0">
        <header
          class="bg-background sticky top-0 z-10 flex h-14 shrink-0 items-center gap-2 border-b px-4"
        >
          <button hlmSidebarTrigger aria-label="Toggle navigation"></button>
          <hlm-separator orientation="vertical" class="mr-2 h-4 data-vertical:self-center" />
          <h1 class="truncate text-base font-medium">{{ pageTitle() }}</h1>

          <button
            hlmBtn
            variant="ghost"
            class="ml-auto h-10 gap-2 px-2"
            type="button"
            [hlmDropdownMenuTrigger]="userMenu"
            align="end"
            aria-label="User menu for {{ user().displayName }}"
          >
            <hlm-avatar size="sm">
              <span hlmAvatarFallback>{{ user().initials }}</span>
            </hlm-avatar>
            <span class="hidden text-sm font-medium sm:inline"
              >{{ user().displayName }}
              <span class="text-muted-foreground font-normal">({{ user().role }})</span></span
            >
            <ng-icon name="lucideChevronDown" class="text-muted-foreground" aria-hidden="true" />
          </button>

          <ng-template #userMenu>
            <hlm-dropdown-menu class="w-56">
              <hlm-dropdown-menu-label>
                <div class="text-sm font-medium">{{ user().displayName }}</div>
                <div class="text-muted-foreground text-xs font-normal">{{ user().email }}</div>
              </hlm-dropdown-menu-label>
              <hlm-dropdown-menu-separator />
              <hlm-dropdown-menu-group>
                @if (isAdmin()) {
                  <a hlmDropdownMenuItem routerLink="/settings/users">
                    <ng-icon name="lucideSettings" aria-hidden="true" />
                    Settings
                  </a>
                }
                <button hlmDropdownMenuItem type="button" (triggered)="theme.toggle()">
                  <ng-icon [name]="isDark() ? 'lucideSun' : 'lucideMoon'" aria-hidden="true" />
                  {{ isDark() ? 'Light mode' : 'Dark mode' }}
                </button>
              </hlm-dropdown-menu-group>
              <hlm-dropdown-menu-separator />
              <button hlmDropdownMenuItem type="button" (triggered)="signOut()">
                <ng-icon name="lucideLogOut" aria-hidden="true" />
                Sign out
              </button>
            </hlm-dropdown-menu>
          </ng-template>
        </header>

        <div class="flex-1 p-6">
          <router-outlet />
        </div>
      </main>
    </div>
    <hlm-toaster [theme]="theme.theme()" [duration]="8000" closeButton />
  `,
})
export class Shell {
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  protected readonly theme = inject(ThemeService);

  private readonly auth = inject(AuthService);
  /** The instance's own name (INTELCRON_APP_NAME) replaces "IntelCron" and its logo. */
  protected readonly appName = this.auth.appName;
  protected readonly customAppName = this.auth.customAppName;
  protected readonly navItems = computed(() =>
    this.auth.user()?.role === 'viewer' ? NAV_ITEMS.filter((i) => !i.notForViewers) : NAV_ITEMS,
  );
  /** The signed-in user (the auth guard guarantees one inside the shell). */
  protected readonly user = computed(() => {
    const me = this.auth.user();
    const displayName = me?.displayName ?? '';
    const initials = displayName
      .split(/\s+/)
      .filter(Boolean)
      .slice(0, 2)
      .map((part) => part[0]?.toUpperCase())
      .join('');
    return { displayName, email: me?.email ?? '', role: me?.role ?? '', initials: initials || '?' };
  });
  /** Settings (user management) is for Admins only. */
  protected readonly isAdmin = computed(() => this.auth.user()?.role === 'admin');
  protected readonly canCreate = this.auth.canCreate;

  protected async signOut(): Promise<void> {
    await this.auth.signOut();
    await this.router.navigate(['/sign-in']);
  }
  protected readonly isDark = computed(() => this.theme.theme() === 'dark');

  /** Emits the URL after each navigation, so pageTitle re-evaluates. */
  private readonly navigationEnd = toSignal(
    this.router.events.pipe(
      filter((e) => e instanceof NavigationEnd),
      map((e) => e.urlAfterRedirects),
    ),
  );

  /** Heading of the active child route (route `data.heading`). */
  protected readonly pageTitle = computed(() => {
    this.navigationEnd();
    let snapshot = this.route.snapshot;
    while (snapshot.firstChild) {
      snapshot = snapshot.firstChild;
    }
    const heading: unknown = snapshot.data['heading'];
    return typeof heading === 'string' ? heading : '';
  });
}
