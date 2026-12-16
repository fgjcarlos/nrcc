import { fireEvent, type RenderResult } from '@testing-library/react';

/** Opens the surface's side sheet (its Edit button), as an operator would before editing. */
export function openSurfaceSheet<T extends RenderResult>(result: T): T {
  const edit = result.container.querySelector<HTMLButtonElement>('[data-testid$="-edit"]');
  if (edit) fireEvent.click(edit);
  return result;
}
