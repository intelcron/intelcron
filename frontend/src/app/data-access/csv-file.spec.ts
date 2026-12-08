import { HttpErrorResponse, HttpHeaders, HttpResponse } from '@angular/common/http';
import { signal } from '@angular/core';
import { toast, toastState } from '@spartan-ng/brain/sonner';
import { of, throwError } from 'rxjs';
import type { StrictHttpResponse } from '../api/generated/strict-http-response';
import { ApiError } from './api-error';
import { type CsvFile, downloadCsv, fileNameOf, saveCsvFile, toCsvFile } from './csv-file';

describe('CSV exports', () => {
  afterEach(() => toast.dismiss());

  it('takes the file name from Content-Disposition, else the fallback', () => {
    const headers = new HttpHeaders({
      'Content-Disposition': 'attachment; filename="intelcron-observables-s7-20261203-1015.csv"',
    });
    expect(fileNameOf(headers, 'x.csv')).toBe('intelcron-observables-s7-20261203-1015.csv');
    expect(fileNameOf(new HttpHeaders(), 'x.csv')).toBe('x.csv');
  });

  it('reads a response as a file, and a refusal as an ApiError with its detail', async () => {
    const ok = new HttpResponse({
      body: 'Observable value\n',
      headers: new HttpHeaders({ 'Content-Disposition': 'attachment; filename="a.csv"' }),
    }) as StrictHttpResponse<string>;
    expect(await toCsvFile(of(ok))).toEqual({ name: 'a.csv', text: 'Observable value\n' });

    const detail =
      'This export has 134200 rows; the limit is 100000. Narrow the filters and try again.';
    const refused = new HttpErrorResponse({
      status: 422,
      error: JSON.stringify({
        type: 'about:blank',
        title: 'Unprocessable Entity',
        status: 422,
        detail,
      }),
    });
    const error = await toCsvFile(throwError(() => refused)).catch((e: unknown) => e);
    expect(error).toBeInstanceOf(ApiError);
    expect((error as ApiError).message).toBe(detail);
    expect((error as ApiError).status).toBe(422);
  });

  it('is busy while it runs, then saves the file', async () => {
    const busy = signal(false);
    const saved: CsvFile[] = [];
    let resolve: (f: CsvFile) => void = () => undefined;
    const done = downloadCsv(
      busy,
      () => new Promise<CsvFile>((r) => (resolve = r)),
      (f) => saved.push(f),
    );
    expect(busy()).toBe(true);
    resolve({ name: 'a.csv', text: 'x' });
    await done;
    expect(busy()).toBe(false);
    expect(saved).toEqual([{ name: 'a.csv', text: 'x' }]);
  });

  it('shows a failed export as an error toast and saves nothing', async () => {
    const busy = signal(false);
    const save = vi.fn();
    await downloadCsv(busy, () => Promise.reject(new ApiError('Too many rows.', 422)), save);
    expect(busy()).toBe(false);
    expect(save).not.toHaveBeenCalled();
    expect(toastState.toasts().map((t) => [t.type, t.title])).toEqual([
      ['error', 'Too many rows.'],
    ]);
  });

  it('saves through a temporary download link', () => {
    const create = vi.fn(() => 'blob:csv');
    const revoke = vi.fn();
    Object.assign(URL, { createObjectURL: create, revokeObjectURL: revoke });
    const clicked: HTMLAnchorElement[] = [];
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
      this: HTMLAnchorElement,
    ) {
      clicked.push(this);
    });
    saveCsvFile({ name: 'intelcron-observables.csv', text: 'a,b\n' });
    expect(create).toHaveBeenCalledTimes(1);
    expect(clicked.map((a) => [a.download, a.href])).toEqual([
      ['intelcron-observables.csv', 'blob:csv'],
    ]);
    expect(document.querySelector('a[download]')).toBeNull();
    click.mockRestore();
  });
});
