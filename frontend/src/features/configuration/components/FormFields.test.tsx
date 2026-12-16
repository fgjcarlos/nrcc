import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { InputField, SelectField, ToggleField } from './FormFields';

const noop = vi.fn();

// S8: each field is a row (label | control | status chip), stacked below md.
describe('FormFields rows', () => {
  it('InputField keeps label, control and status chip in one row', () => {
    render(
      <InputField label="UI Port" field="uiPort" value={1880} onChange={noop} help="Help text" status={<span>Pendiente</span>} />,
    );
    const input = screen.getByLabelText(/UI Port/);
    const row = input.closest('[data-field-row]') as HTMLElement;
    expect(row).not.toBeNull();
    expect(row).toHaveClass('md:grid-cols-[200px_minmax(0,1fr)_auto]');
    expect(row).toContainElement(screen.getByText('Pendiente'));
    expect(row).toContainElement(screen.getByText('Help text'));
    // Label cell comes first, control cell second, chip cell last.
    expect(row.children).toHaveLength(3);
    expect(row.children[0]).toContainElement(screen.getByText('UI Port'));
    expect(row.children[1]).toContainElement(input);
    expect(row.children[1]).toContainElement(screen.getByText('Help text'));
    expect(row.children[2]).toHaveTextContent('Pendiente');
    // The label stays associated with the control.
    expect(screen.getByText('UI Port').closest('label')).toHaveAttribute('for', input.id);
  });

  it('SelectField and ToggleField render as rows with their chip', () => {
    render(
      <>
        <SelectField label="Level" field="loggingConsoleLevel" value="info" onChange={noop} options={[{ value: 'info', label: 'Info' }]} status={<span>Reinicio</span>} />
        <ToggleField label="Metrics" field="loggingConsoleMetrics" value onChange={noop} help="Toggle help" status={<span>Pendiente</span>} />
      </>,
    );
    const select = screen.getByRole('combobox');
    expect(select.closest('[data-field-row]')).toContainElement(screen.getByText('Reinicio'));
    const toggle = screen.getByRole('button', { name: /Metrics/ });
    const row = toggle.closest('[data-field-row]') as HTMLElement;
    expect(row).toContainElement(screen.getByText('Pendiente'));
    expect(row.children[1]).toContainElement(toggle);
    expect(row.children[1]).toContainElement(screen.getByText('Toggle help'));
  });

  it('a field without a status still renders a row', () => {
    render(<InputField label="Host" value="x" onChange={noop} />);
    expect(screen.getByLabelText('Host').closest('[data-field-row]')).not.toBeNull();
  });
});
