import { HttpErrorResponse } from '@angular/common/http';
import type { Problem } from '../api/generated/models/problem';

/** A failed API request, with the message to show and the field it points at (if any). */
export class ApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
    /** JSON Pointer of the invalid field, e.g. "/email". */
    readonly pointer?: string,
  ) {
    super(message);
  }
}

/** Maps an HTTP error to ApiError with the problem's detail (RFC 9457) and first field pointer. */
export function toApiError(e: unknown): ApiError {
  if (e instanceof HttpErrorResponse) {
    if (e.status === 0) {
      return new ApiError('Cannot reach the IntelCron server. Try again in a moment.', 0);
    }
    const problem = parseProblem(e.error);
    const field = problem?.errors?.[0];
    return new ApiError(
      field?.detail ?? problem?.detail ?? problem?.title ?? 'Something went wrong. Try again.',
      e.status,
      field?.pointer,
    );
  }
  return new ApiError('Something went wrong. Try again.', 0);
}

/** The problem body: parsed JSON, or JSON text (requests without a response body read errors as text). */
function parseProblem(body: unknown): Partial<Problem> | null {
  if (typeof body === 'string') {
    try {
      return JSON.parse(body) as Partial<Problem>;
    } catch {
      return null;
    }
  }
  return body as Partial<Problem> | null;
}
