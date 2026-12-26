import { it, expect, vi, afterEach } from 'vitest';
import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ProbeDetail } from './ProbeDetail';
import type { ProbeConfig } from '../api/types';

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

// Render the page for a critical probe with a stubbed server. The server looks
// up the response to a GET request in responses, by its path. It passes every
// other request to onChange. The returned mock is the page's onConfigUpdated.
function renderDetail(responses: Record<string, unknown>, onChange: (request: string) => void = () => {}) {
  const config = { id: 1, name: 'Probe', last_status: 'ok', status: 'critical' } as ProbeConfig;
  vi.stubGlobal('localStorage', { getItem: () => 'test-token' });
  vi.stubGlobal('fetch', async (url: string, { method }: RequestInit) => {
    if (method) onChange(`${method} ${url}`);
    return Response.json(method ? {} : { '/api/probe-configs/1': config, ...responses }[url] ?? []);
  });
  const onConfigUpdated = vi.fn();

  render(
    <QueryClientProvider client={new QueryClient()}>
      <ProbeDetail config={config} onBack={() => {}} onConfigUpdated={onConfigUpdated} />
    </QueryClientProvider>
  );
  return onConfigUpdated;
}

it('shows the probe status from the server, and each result with its own status', async () => {
  renderDetail({ '/api/results/1': [{ id: 1, status: 'ok', message: 'm', executed_at: '2024-01-15T12:00:00Z' }] });

  expect(await screen.findByText('ok')).toHaveClass('bg-green-500');
  expect(screen.getByText('critical')).toHaveClass('bg-red-500');
  expect(screen.queryByText('Incidents')).not.toBeInTheDocument();
});

it('refetches the probe status every 30 seconds', async () => {
  vi.useFakeTimers();
  const responses: Record<string, unknown> = {};
  renderDetail(responses);
  await act(() => vi.advanceTimersByTimeAsync(1000));
  expect(screen.getByText('critical')).toBeInTheDocument();

  responses['/api/probe-configs/1'] = { id: 1, name: 'Probe', status: 'ok' };
  await act(() => vi.advanceTimersByTimeAsync(30000));
  expect(screen.getByText('ok')).toHaveClass('bg-green-500');
});

it('lists incidents, and refreshes the status after the user acknowledges one', async () => {
  const seen = '2024-01-15T12:00:00Z';
  const acknowledgedAt = '2024-01-16T12:00:00Z';
  const open = { id: 8, key: 'b', summary: 'Failed write', url: 'https://example.com/b', first_seen_at: seen };
  const closed = { id: 7, key: 'a', summary: 'Merged a held PR', url: 'javascript:alert(1)', first_seen_at: seen, acknowledged_at: acknowledgedAt };
  const responses: Record<string, unknown> = { '/api/probe-configs/1/incidents': [open, closed] };
  const requests: string[] = [];
  const onConfigUpdated = renderDetail(responses, request => {
    requests.push(request);
    responses['/api/probe-configs/1/incidents'] = [{ ...open, acknowledged_at: acknowledgedAt }, closed];
    responses['/api/probe-configs/1'] = { id: 1, name: 'Probe', status: 'ok' };
  });

  expect(await screen.findByText('Incidents')).toBeInTheDocument();
  expect(screen.getByText('Merged a held PR')).toBeInTheDocument();
  expect(screen.getAllByRole('link').map(a => a.getAttribute('href'))).toEqual(['https://example.com/b']);
  expect(screen.getAllByText(`First seen ${new Date(seen).toLocaleString()}`)).toHaveLength(2);
  const acknowledgedText = `Acknowledged ${new Date(acknowledgedAt).toLocaleString()}`;
  expect(screen.getAllByText(acknowledgedText)).toHaveLength(1);

  await userEvent.click(screen.getByRole('button', { name: /^Acknowledge/ }));

  expect(await screen.findByText('ok')).toHaveClass('bg-green-500');
  expect(await screen.findAllByText(acknowledgedText)).toHaveLength(2);
  expect(screen.queryByRole('button', { name: /^Acknowledge/ })).not.toBeInTheDocument();
  expect(requests).toEqual(['PUT /api/incidents/8/acknowledge']);
  expect(onConfigUpdated).toHaveBeenLastCalledWith(responses['/api/probe-configs/1']);
});

it('shows the given probe, not the one from an earlier visit', async () => {
  const client = new QueryClient();
  const show = (status: string) => render(
    <QueryClientProvider client={client}>
      <ProbeDetail config={{ id: 1, name: 'Probe', status } as ProbeConfig} onBack={() => {}} />
    </QueryClientProvider>
  );
  vi.stubGlobal('localStorage', { getItem: () => 'test-token' });
  const answer = { id: 1, name: 'Probe', status: 'critical' };
  vi.stubGlobal('fetch', async (url: string) => Response.json(url === '/api/probe-configs/1' ? answer : []));

  const { unmount } = show('critical');
  await waitFor(() => expect(client.isFetching()).toBe(0));
  unmount();
  await act(() => new Promise(resolve => setTimeout(resolve)));
  vi.stubGlobal('fetch', () => new Promise(() => {}));
  show('ok');

  expect(screen.getByText('ok')).toHaveClass('bg-green-500');
});
