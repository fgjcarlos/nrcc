import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { INITIAL_FORM_DATA } from '../lib/initialFormData';
import { BasicSettings } from './BasicSettings';

describe('BasicSettings UI port', () => {
  it('is editable when settings.js decides the port', () => {
    render(<BasicSettings settings={INITIAL_FORM_DATA} onUpdate={vi.fn()} />);
    expect(screen.getByLabelText(/\(uiPort\)/)).toBeEnabled();
  });

  it('is read-only and names the port when NRCC sets it at launch', () => {
    render(<BasicSettings settings={INITIAL_FORM_DATA} onUpdate={vi.fn()} managedPort={1885} />);
    expect(screen.getByLabelText(/\(uiPort\)/)).toBeDisabled();
    expect(screen.getByText(/1885 \(NODE_RED_PORT\)/)).toBeInTheDocument();
    expect(screen.getByLabelText(/\(uiHost\)/)).toBeEnabled();
  });
});
