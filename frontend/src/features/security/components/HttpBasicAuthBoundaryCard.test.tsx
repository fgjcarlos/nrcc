import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { openSurfaceSheet } from './openSurfaceSheet.testutil';
import { I18nProvider } from '@/i18n';
import { server } from '@/test/msw/server';
import { HttpBasicAuthBoundaryCard } from './HttpBasicAuthBoundaryCard';

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const ok = (data: unknown) =>
  HttpResponse.json({ success: true, data, timestamp: new Date(0).toISOString() });

function renderBoundary(
  props: Omit<Parameters<typeof HttpBasicAuthBoundaryCard>[0], 'onApplied'> & {
    onApplied?: () => void;
  },
) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return openSurfaceSheet(render(
    <QueryClientProvider client={queryClient}>
      <I18nProvider>
        <HttpBasicAuthBoundaryCard {...props} onApplied={props.onApplied ?? vi.fn()} />
      </I18nProvider>
    </QueryClientProvider>,
  ));
}

describe('HttpBasicAuthBoundaryCard — httpNodeAuth', () => {
  it('renders the success palette when the surface is configured', () => {
    renderBoundary({
      surface: 'httpNodeAuth',
      config: { user: 'nodes', pass: '$2a$hash' },
      rawSettingsContent: '',
      expectedRevision: 'rev',
      editable: true,
    });
    const card = screen.getByTestId('boundary-httpNodeAuth');
    expect(card).toBeInTheDocument();
    const chip = card.querySelector('[role="status"]');
    expect(chip?.className).toMatch(/bg-ds-success/);
  });

  it('keeps the surface state palette and shows the read-only notice when not editable', () => {
    renderBoundary({
      surface: 'httpNodeAuth',
      config: { user: 'nodes' },
      rawSettingsContent: '',
      expectedRevision: 'rev',
      editable: false,
    });
    const card = screen.getByTestId('boundary-httpNodeAuth');
    const chip = card.querySelector('[role="status"]');
    // T10: the chip reports the surface state; read-only is the notice's job.
    expect(chip?.className).toMatch(/bg-ds-success/);
    expect(screen.getByTestId('boundary-httpNodeAuth-readonly')).toBeInTheDocument();
  });

  it('asks for a plain password and submits it as typed for the backend to hash', async () => {
    const user = userEvent.setup();
    let posted: unknown;
    server.use(
      http.post('/api/config/apply', async ({ request }) => {
        posted = await request.json();
        return ok({ configuration: {}, document: {} });
      }),
    );
    renderBoundary({
      surface: 'httpNodeAuth',
      config: { user: 'nodes', pass: '$2a$hash' },
      rawSettingsContent: '',
      expectedRevision: 'rev',
      editable: true,
    });
    const card = screen.getByRole('dialog', { name: 'Node HTTP auth' });
    expect(card).toHaveTextContent('Password');
    expect(card).not.toHaveTextContent('(bcrypt hash)');
    const passInput = screen.getByTestId('boundary-httpNodeAuth-pass');
    expect(passInput).toHaveAttribute('type', 'password');
    fireEvent.change(passInput, { target: { value: 'plain-text' } });
    expect(screen.queryByTestId('boundary-httpNodeAuth-bcrypt-warning')).not.toBeInTheDocument();
    await user.click(screen.getByTestId('boundary-httpNodeAuth-save'));
    // Save opens the review drawer (P1 #1); its Apply sends the request.
    await user.click(screen.getByTestId('review-changes-panel-apply'));
    await waitFor(() => expect(posted).toBeDefined());
    expect((posted as { httpNodeAuth?: { pass: string } }).httpNodeAuth?.pass).toBe(
      'plain-text',
    );
  });

  it('submits the httpNodeAuth payload on save', async () => {
    const user = userEvent.setup();
    const onApplied = vi.fn();
    let posted: unknown;
    server.use(
      http.post('/api/config/apply', async ({ request }) => {
        posted = await request.json();
        return ok({ configuration: {}, document: {} });
      }),
    );
    renderBoundary({
      surface: 'httpNodeAuth',
      config: null,
      rawSettingsContent: '',
      expectedRevision: 'rev',
      editable: true,
      onApplied,
    });
    const userInput = screen.getByTestId('boundary-httpNodeAuth-user');
    await user.type(userInput, 'nodes');
    const passInput = screen.getByTestId('boundary-httpNodeAuth-pass');
    await user.type(passInput, '$2a$hash');
    await user.click(screen.getByTestId('boundary-httpNodeAuth-save'));
    // Save opens the review drawer (P1 #1); its Apply sends the request.
    await user.click(screen.getByTestId('review-changes-panel-apply'));
    await waitFor(() => expect(onApplied).toHaveBeenCalled());
    expect((posted as { httpNodeAuth?: { user: string } }).httpNodeAuth?.user).toBe(
      'nodes',
    );
  });
});

describe('HttpBasicAuthBoundaryCard — httpStaticAuth', () => {
  it('renders with a different test id namespace', () => {
    renderBoundary({
      surface: 'httpStaticAuth',
      config: { user: 'static' },
      rawSettingsContent: '',
      expectedRevision: 'rev',
      editable: true,
    });
    expect(screen.getByTestId('boundary-httpStaticAuth')).toBeInTheDocument();
    expect(screen.getByTestId('boundary-httpStaticAuth-user')).toBeInTheDocument();
    expect(screen.getByTestId('boundary-httpStaticAuth-pass')).toBeInTheDocument();
  });

  it('shows the migration banner when rawSettingsContent carries the legacy alias', () => {
    renderBoundary({
      surface: 'httpStaticAuth',
      config: null,
      rawSettingsContent: 'module.exports = { staticAuth: { user: "x", pass: "[redacted]" } };',
      expectedRevision: 'rev',
      editable: true,
    });
    expect(screen.getByTestId('boundary-httpStaticAuth-legacy')).toBeInTheDocument();
  });

  it('renders the success palette and applies when the surface is configured', async () => {
    const user = userEvent.setup();
    const onApplied = vi.fn();
    server.use(
      http.post('/api/config/apply', async ({ request }) => {
        await request.json();
        return ok({ configuration: {}, document: {} });
      }),
    );
    renderBoundary({
      surface: 'httpStaticAuth',
      config: { user: 'static', pass: '$2b$hash' },
      rawSettingsContent: '',
      expectedRevision: 'rev',
      editable: true,
      onApplied,
    });
    const card = screen.getByTestId('boundary-httpStaticAuth');
    const chip = card.querySelector('[role="status"]');
    expect(chip?.className).toMatch(/bg-ds-success/);
    // The drawer lists real changes only, so change the user.
    const userInput = screen.getByTestId('boundary-httpStaticAuth-user');
    await user.clear(userInput);
    await user.type(userInput, 'static-ops');
    await user.click(screen.getByTestId('boundary-httpStaticAuth-save'));
    // Save opens the review drawer (P1 #1); its Apply sends the request.
    await user.click(screen.getByTestId('review-changes-panel-apply'));
    await waitFor(() => expect(onApplied).toHaveBeenCalled());
  });
});
