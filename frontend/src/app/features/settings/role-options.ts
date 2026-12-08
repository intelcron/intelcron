import { ChangeDetectionStrategy, Component, input, model } from '@angular/core';
import type { Role } from '../../data-access/users-api';
import { ROLE_OPTIONS } from './user-labels';

let nextId = 0;

/** Role picker: native radio buttons with what each role may do. Presentational. */
@Component({
  selector: 'app-role-options',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <fieldset class="grid gap-2">
      <legend class="mb-2 text-sm font-medium">{{ legend() }}</legend>
      @for (option of options; track option.value) {
        <label
          class="has-[:checked]:border-primary has-[:checked]:bg-accent/40 has-[:focus-visible]:ring-ring/50 flex cursor-pointer gap-3 rounded-md border px-3 py-2.5 has-[:focus-visible]:ring-[3px]"
        >
          <input
            type="radio"
            class="accent-primary mt-0.5 size-4 shrink-0"
            [name]="name"
            [value]="option.value"
            [checked]="value() === option.value"
            [attr.aria-describedby]="name + '-' + option.value + '-hint'"
            (change)="value.set(option.value)"
          />
          <span class="grid gap-0.5">
            <span class="text-sm font-medium">{{ option.label }}</span>
            <span
              [id]="name + '-' + option.value + '-hint'"
              class="text-muted-foreground text-xs"
              >{{ option.hint }}</span
            >
          </span>
        </label>
      }
    </fieldset>
  `,
})
export class RoleOptions {
  readonly value = model.required<Role>();
  readonly legend = input('Role');
  protected readonly options = ROLE_OPTIONS;
  protected readonly name = `role-options-${nextId++}`;
}
