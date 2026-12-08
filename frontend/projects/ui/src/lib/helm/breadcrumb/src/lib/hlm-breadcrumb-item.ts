import { Directive } from '@angular/core';
import { classes } from '@spartan-ng/helm/utils';

@Directive({
  selector: '[hlmBreadcrumbItem]',
  exportAs: 'hlmBreadcrumbItem',
  host: {
    'data-slot': 'breadcrumb-item',
  },
})
export class HlmBreadcrumbItem {
  constructor() {
    classes(() => 'gap-1.5 inline-flex min-w-0 max-w-full items-center');
  }
}
