import type { HttpHeaders } from '@angular/common/http';
import type { WritableSignal } from '@angular/core';
import { toast } from '@spartan-ng/brain/sonner';
import { catchError, firstValueFrom, map, type Observable, throwError } from 'rxjs';
import type { StrictHttpResponse } from '../api/generated/strict-http-response';
import { toApiError } from './api-error';

/** A downloaded CSV export: its file name (from the server) and contents. */
export interface CsvFile {
  name: string;
  text: string;
}

/** The file name in a `Content-Disposition: attachment; filename="…"` header, else the fallback. */
export function fileNameOf(headers: HttpHeaders, fallback: string): string {
  const match = /filename="([^"]+)"/.exec(headers.get('Content-Disposition') ?? '');
  return match?.[1] ?? fallback;
}

/** Reads an export response as a CsvFile; failures become ApiError (e.g. 422: too many rows, with the count). */
export function toCsvFile(
  request: Observable<StrictHttpResponse<string>>,
  fallbackName = 'intelcron-observables.csv',
): Promise<CsvFile> {
  return firstValueFrom(
    request.pipe(
      map((r) => ({ name: fileNameOf(r.headers, fallbackName), text: r.body })),
      catchError((e: unknown) => throwError(() => toApiError(e))),
    ),
  );
}

/** Saves a CsvFile through the browser's download (a temporary object URL on a clicked link). */
export function saveCsvFile(file: CsvFile, doc: Document = document): void {
  const url = URL.createObjectURL(new Blob([file.text], { type: 'text/csv;charset=utf-8' }));
  const link = doc.createElement('a');
  link.href = url;
  link.download = file.name;
  link.hidden = true;
  doc.body.append(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url));
}

/**
 * Runs one export for a page's Export button: sets `busy` while it runs, saves the file, and shows a failure
 * (e.g. "This export has 134200 rows; the limit is 100000. …") as an error toast.
 */
export async function downloadCsv(
  busy: WritableSignal<boolean>,
  load: () => Promise<CsvFile>,
  save: (file: CsvFile) => void = saveCsvFile,
): Promise<void> {
  busy.set(true);
  try {
    save(await load());
  } catch (e) {
    toast.error((e as Error).message || 'The export failed. Try again.');
  } finally {
    busy.set(false);
  }
}
