import type { Folder } from '../../data-access/queries-api';

/** A Folder with its full path, e.g. "OT Devices / PLCs". */
export interface FolderPath {
  id: string;
  path: string;
}

/** Every Folder with its path from the top, sorted by path (for selects). */
export function folderPaths(folders: readonly Folder[]): FolderPath[] {
  const byId = new Map(folders.map((f) => [f.id, f]));
  const pathOf = (f: Folder, seen = new Set<string>()): string => {
    const parent = f.parentId ? byId.get(f.parentId) : undefined;
    if (!parent || seen.has(parent.id)) {
      return f.name;
    }
    seen.add(f.id);
    return `${pathOf(parent, seen)} / ${f.name}`;
  };
  return folders
    .map((f) => ({ id: f.id, path: pathOf(f) }))
    .sort((a, b) => a.path.localeCompare(b.path));
}

/** The Folders from the top down to (and including) folderId, for a breadcrumb. */
export function folderChain(
  folders: readonly Folder[],
  folderId: string | null | undefined,
): Folder[] {
  const byId = new Map(folders.map((f) => [f.id, f]));
  const chain: Folder[] = [];
  for (
    let f = folderId ? byId.get(folderId) : undefined;
    f && !chain.includes(f);
    f = f.parentId ? byId.get(f.parentId) : undefined
  ) {
    chain.unshift(f);
  }
  return chain;
}
