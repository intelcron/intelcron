import { computed, inject, Injectable, signal } from '@angular/core';
import { rxResource } from '@angular/core/rxjs-interop';
import { AuthService } from '../../data-access/auth';
import { UnifiedViewsApi, type VersionedView } from '../../data-access/unified-views-api';

/**
 * The Unified view shown on its page, loaded once for the header and every tab (provided by UnifiedViewPage).
 * Prototype ids (v-…) load nothing: their tabs use the mock data.
 */
@Injectable()
export class UnifiedViewContext {
  private readonly api = inject(UnifiedViewsApi);
  private readonly auth = inject(AuthService);

  /** Set by UnifiedViewPage from the route. */
  readonly viewId = signal('');
  readonly isMock = computed(() => this.viewId().startsWith('v-'));

  readonly view = rxResource({
    params: () => (this.isMock() || !this.viewId() ? undefined : this.viewId()),
    stream: ({ params }) => this.api.get(params),
  });
  readonly value = computed(() => (this.view.hasValue() ? this.view.value()?.view : undefined));
  /** The version the view was read at, for If-Match. */
  readonly etag = computed(() => (this.view.hasValue() ? (this.view.value()?.etag ?? '') : ''));

  /** Its author and Admins change and delete it (docs/PRODUCT.md: Unified view). */
  readonly canChange = computed(() => {
    const me = this.auth.user();
    const v = this.value();
    return !!me && !!v && (me.role === 'admin' || (me.role === 'analyst' && v.author.id === me.id));
  });

  /** Shows the view a change returned, without reloading it. */
  apply(changed: VersionedView): void {
    this.view.set(changed);
  }
}
