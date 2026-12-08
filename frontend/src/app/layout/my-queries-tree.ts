import { NgTemplateOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { RouterLink, RouterLinkActive } from '@angular/router';
import { NgIcon, provideIcons } from '@ng-icons/core';
import {
  lucideChevronRight,
  lucideFolder,
  lucideFolderOpen,
  lucideFolderPlus,
} from '@ng-icons/lucide';
import { HlmCollapsibleImports } from '@spartan-ng/helm/collapsible';
import { HlmSidebarImports } from '@spartan-ng/helm/sidebar';
import { AuthService } from '../data-access/auth';
import { type ApiError, QueriesApi, type QueryTree } from '../data-access/queries-api';
import { folderPaths } from '../features/queries/folder-paths';
import { type NewFolderRequest, NewFolderDialog } from '../features/queries/new-folder-dialog';
import { CONNECTOR_LABELS } from '../mock/query-tree';

/** A leaf of the tree: a Query (with its Connector) or a Unified view (one item, its members not nested). */
interface TreeQuery {
  kind: 'query';
  id: string;
  name: string;
  /** The short tag before the name: the Connector, or "View". */
  connectorLabel: string;
  paused: boolean;
  link: string[];
  ariaLabel: string;
}

interface TreeFolder {
  kind: 'folder';
  id: string;
  name: string;
  children: TreeNode[];
}

type TreeNode = TreeFolder | TreeQuery;

/**
 * Builds the nested tree: Folders first (by name), then Queries and Unified views (by name), at every level. Items
 * without a Folder are left out: the sidebar shows organized ones only (the overviews list all).
 */
function buildTree(data: QueryTree | undefined): TreeNode[] {
  if (!data) {
    return [];
  }
  const folders = new Map<string, TreeFolder>(
    data.folders.map((f) => [f.id, { kind: 'folder', id: f.id, name: f.name, children: [] }]),
  );
  const top: TreeNode[] = [];
  for (const f of data.folders) {
    const node = folders.get(f.id) as TreeFolder;
    ((f.parentId && folders.get(f.parentId)?.children) || top).push(node);
  }
  for (const q of data.queries) {
    const node: TreeQuery = {
      kind: 'query',
      id: q.id,
      name: q.name,
      connectorLabel: CONNECTOR_LABELS[q.connector],
      paused: q.status === 'paused',
      link: ['/queries', q.id],
      ariaLabel: `${q.name} (${CONNECTOR_LABELS[q.connector]})`,
    };
    const folder = q.folderId ? folders.get(q.folderId) : undefined;
    folder?.children.push(node);
  }
  for (const v of data.views ?? []) {
    const folder = v.folderId ? folders.get(v.folderId) : undefined;
    folder?.children.push({
      kind: 'query',
      id: v.id,
      name: v.name,
      connectorLabel: 'View',
      paused: false,
      link: ['/unified-views', v.id],
      ariaLabel: `${v.name} (Unified view)`,
    });
  }
  const sort = (nodes: TreeNode[]) => {
    nodes.sort((a, b) =>
      a.kind === b.kind ? a.name.localeCompare(b.name) : a.kind === 'folder' ? -1 : 1,
    );
    nodes.forEach((n) => n.kind === 'folder' && sort(n.children));
  };
  sort(top);
  return top;
}

/**
 * "Folders" section of the side navigation: the Organization-wide Folders and the Queries in them
 * (docs/PRODUCT.md: Folder). Queries without a Folder are only in the Queries overview. Analysts and Admins add Folders here. Unified views
 * join the tree with their own slice. Hidden when the sidebar is collapsed to icons.
 */
@Component({
  selector: 'app-my-queries-tree',
  imports: [
    NgTemplateOutlet,
    RouterLink,
    RouterLinkActive,
    NgIcon,
    HlmSidebarImports,
    HlmCollapsibleImports,
    NewFolderDialog,
  ],
  providers: [
    provideIcons({ lucideChevronRight, lucideFolder, lucideFolderOpen, lucideFolderPlus }),
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'contents' },
  template: `
    <section
      hlmSidebarGroup
      aria-labelledby="my-queries-label"
      class="group-data-[collapsible=icon]:hidden"
    >
      <div hlmSidebarGroupLabel id="my-queries-label">Folders</div>
      @if (canCreate()) {
        <button
          hlmSidebarGroupAction
          type="button"
          title="New folder"
          aria-label="New folder"
          (click)="openFolderDialog()"
        >
          <ng-icon name="lucideFolderPlus" aria-hidden="true" />
        </button>
      }
      <div hlmSidebarGroupContent>
        @if (api.tree.error()) {
          <p class="text-sidebar-foreground/70 px-2 text-xs">Could not load the Folders.</p>
        } @else if (api.tree.hasValue() && !tree().length) {
          <p class="text-sidebar-foreground/70 px-2 text-xs">
            No Folders yet. Put Queries in a Folder to see them here.
          </p>
        }
        <ul hlmSidebarMenu>
          @for (node of tree(); track node.id) {
            <li hlmSidebarMenuItem>
              @if (asQuery(node); as query) {
                <a
                  hlmSidebarMenuButton
                  size="sm"
                  [routerLink]="query.link"
                  routerLinkActive
                  ariaCurrentWhenActive="page"
                  #topRla="routerLinkActive"
                  [isActive]="topRla.isActive"
                  [attr.aria-label]="query.ariaLabel"
                >
                  <ng-container *ngTemplateOutlet="queryLabel; context: { $implicit: query }" />
                </a>
              } @else {
                <div
                  hlmCollapsible
                  class="min-w-0"
                  [expanded]="isOpen(node.id)"
                  (expandedChange)="setOpen(node.id, $event)"
                >
                  <button hlmCollapsibleTrigger hlmSidebarMenuButton class="w-full">
                    <ng-container *ngTemplateOutlet="branchLabel; context: { $implicit: node }" />
                  </button>
                  <div hlmCollapsibleContent>
                    <ng-container
                      *ngTemplateOutlet="branchChildren; context: { $implicit: childrenOf(node) }"
                    />
                  </div>
                </div>
              }
            </li>
          }
        </ul>
      </div>
    </section>

    <!-- Nested levels: sub-folders and Queries -->
    <ng-template #branchChildren let-nodes>
      <ul hlmSidebarMenuSub class="ms-2.5 me-0 ps-1.5 pe-0">
        @for (node of asNodes(nodes); track node.id) {
          <li hlmSidebarMenuSubItem>
            @if (asQuery(node); as query) {
              <a
                hlmSidebarMenuSubButton
                size="sm"
                [routerLink]="query.link"
                routerLinkActive
                ariaCurrentWhenActive="page"
                #rla="routerLinkActive"
                [isActive]="rla.isActive"
                [attr.aria-label]="query.ariaLabel"
              >
                <ng-container *ngTemplateOutlet="queryLabel; context: { $implicit: query }" />
              </a>
            } @else {
              <div
                hlmCollapsible
                class="min-w-0"
                [expanded]="isOpen(node.id)"
                (expandedChange)="setOpen(node.id, $event)"
              >
                <button hlmCollapsibleTrigger hlmSidebarMenuSubButton class="w-full">
                  <ng-container *ngTemplateOutlet="branchLabel; context: { $implicit: node }" />
                </button>
                <div hlmCollapsibleContent>
                  <ng-container
                    *ngTemplateOutlet="branchChildren; context: { $implicit: childrenOf(node) }"
                  />
                </div>
              </div>
            }
          </li>
        }
      </ul>
    </ng-template>

    <!-- Connector tag + name for a Query (muted when paused) -->
    <ng-template #queryLabel let-query>
      <span
        class="bg-sidebar-accent text-sidebar-foreground/70 shrink-0 rounded px-1 py-px text-[10px] leading-4 font-medium"
        >{{ query.connectorLabel }}</span
      >
      <span class="min-w-0 truncate" [class.opacity-60]="query.paused">{{ query.name }}</span>
    </ng-template>

    <!-- Chevron + icon + name for Folders -->
    <ng-template #branchLabel let-node>
      <ng-icon
        name="lucideChevronRight"
        class="transition-transform"
        [class.rotate-90]="isOpen(node.id)"
        aria-hidden="true"
      />
      <ng-icon [name]="isOpen(node.id) ? 'lucideFolderOpen' : 'lucideFolder'" aria-hidden="true" />
      <span class="min-w-0 truncate">{{ node.name }}</span>
    </ng-template>

    <app-new-folder-dialog (create)="createFolder($event)" />
  `,
})
export class MyQueriesTree {
  protected readonly api = inject(QueriesApi);
  private readonly auth = inject(AuthService);
  private readonly folderDialog = viewChild.required(NewFolderDialog);

  private readonly data = computed(() =>
    this.api.tree.hasValue() ? this.api.tree.value() : undefined,
  );
  protected readonly tree = computed(() => buildTree(this.data()));
  protected readonly canCreate = this.auth.canCreate;

  /** Folders the user opened or closed; others start closed. */
  private readonly expanded = signal<ReadonlySet<string>>(new Set());

  protected isOpen(id: string): boolean {
    return this.expanded().has(id);
  }

  protected setOpen(id: string, open: boolean): void {
    this.expanded.update((current) => {
      const next = new Set(current);
      if (open) {
        next.add(id);
      } else {
        next.delete(id);
      }
      return next;
    });
  }

  protected openFolderDialog(): void {
    this.folderDialog().open(folderPaths(this.data()?.folders ?? []));
  }

  protected async createFolder(request: NewFolderRequest): Promise<void> {
    try {
      const folder = await this.api.createFolder(request.name, request.parentId);
      this.folderDialog().close();
      if (folder.parentId) {
        this.setOpen(folder.parentId, true);
      }
    } catch (e) {
      this.folderDialog().fail(e as ApiError);
    }
  }

  protected childrenOf(node: TreeNode): TreeNode[] {
    return node.kind === 'folder' ? node.children : [];
  }

  /** Template helpers: ng-template context is untyped. */
  protected asNodes(nodes: unknown): TreeNode[] {
    return Array.isArray(nodes) ? (nodes as TreeNode[]) : [];
  }

  protected asQuery(node: TreeNode): TreeQuery | null {
    return node.kind === 'query' ? node : null;
  }
}
