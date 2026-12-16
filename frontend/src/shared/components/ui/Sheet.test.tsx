import { useState } from 'react';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { Sheet, SheetBody, SheetCancel, SheetFooter } from './Sheet';

function Harness({ dirty = false, onClose = vi.fn() }: { dirty?: boolean; onClose?: () => void }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button type="button" onClick={() => setOpen(true)}>Open</button>
      <Sheet open={open} onClose={() => { onClose(); setOpen(false); }} title="Panel" description="Edit things" dirty={dirty}>
        <SheetBody><input aria-label="Name" /></SheetBody>
        <SheetFooter><SheetCancel>Cancel</SheetCancel></SheetFooter>
      </Sheet>
    </>
  );
}

describe('Sheet', () => {
  it('opens as a labelled modal, focuses the first control and returns focus on Escape', async () => {
    const user = userEvent.setup();
    render(<Harness />);
    const opener = screen.getByRole('button', { name: 'Open' });
    await user.click(opener);
    const sheet = screen.getByRole('dialog', { name: 'Panel' });
    expect(sheet).toHaveAttribute('aria-modal', 'true');
    expect(sheet).toHaveAccessibleDescription('Edit things');
    expect(within(sheet).getByLabelText('Name')).toHaveFocus();
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(opener).toHaveFocus();
  });

  it('closes straight away from Cancel when nothing changed', async () => {
    const onClose = vi.fn();
    const user = userEvent.setup();
    render(<Harness onClose={onClose} />);
    await user.click(screen.getByRole('button', { name: 'Open' }));
    await user.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(onClose).toHaveBeenCalledOnce();
  });

  it('asks before discarding unsaved changes', async () => {
    const onClose = vi.fn();
    const user = userEvent.setup();
    render(<Harness dirty onClose={onClose} />);
    await user.click(screen.getByRole('button', { name: 'Open' }));
    await user.click(screen.getByRole('button', { name: 'Close panel' }));
    expect(onClose).not.toHaveBeenCalled();
    const prompt = screen.getByRole('alertdialog');
    await user.click(within(prompt).getByRole('button', { name: 'Keep editing' }));
    expect(screen.getByRole('dialog', { name: 'Panel' })).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Cancel' }));
    await user.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Discard' }));
    expect(onClose).toHaveBeenCalledOnce();
  });
});
