import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { api } from '../api/client';
import { Dashboard } from './Dashboard';
import type { ProbeConfig } from '../api/types';

function makeConfig(id: number, name: string, status: string, attentionCount?: number) {
  return {
    id,
    name,
    probe_type_name: 'debug',
    enabled: true,
    interval: '1h',
    timeout_seconds: 60,
    last_status: 'ok',
    status,
    attention_count: attentionCount,
  };
}

// Render the dashboard with a stubbed server. The returned array collects the
// requests that change something. The respond callback supplies their response.
function renderDashboard(getConfigs: () => object[], respond = () => Response.json({})) {
  const requests: string[] = [];
  vi.stubGlobal('localStorage', { getItem: () => null, setItem: () => {} });
  vi.stubGlobal('fetch', async (url: string, { method, body }: RequestInit) => {
    if (method) {
      requests.push([method, url, body].filter(Boolean).join(' '));
      return respond();
    }
    return Response.json(url === '/api/probe-configs' ? getConfigs() : []);
  });
  api.setToken('test-token');

  render(
    <QueryClientProvider client={new QueryClient()}>
      <Dashboard onProbeClick={() => {}} onFailuresClick={() => {}} />
    </QueryClientProvider>
  );
  return requests;
}

const alarm: Partial<ProbeConfig> = { condition_status: 'critical', alarm: true };
const acknowledged: Partial<ProbeConfig> = { condition_status: 'critical', acknowledged: true };
const incident = { id: 7, key: 'k', summary: 'Merged a held PR', first_seen_at: '2024-01-15T12:00:00Z' };

describe('Dashboard', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('sorts attention between unknown and ok, and counts the waiting items', async () => {
    const configs = [
      makeConfig(1, 'Probe ok', 'ok'),
      makeConfig(2, 'Probe reviews', 'attention', 9),
      makeConfig(3, 'Probe conflicts', 'attention', 2),
      makeConfig(4, 'Probe unknown', 'unknown'),
    ];
    renderDashboard(() => configs);

    expect(await screen.findByText('11 attention')).toHaveClass('text-blue-600');
    expect(screen.getAllByText(/^Probe /).map(e => e.textContent)).toEqual([
      'Probe unknown', 'Probe reviews', 'Probe conflicts', 'Probe ok',
    ]);
  });

  it.each([
    ['2 alarms', 'text-red-600', [alarm, alarm, acknowledged]],
    ['1 alarm', 'text-red-600', [alarm, acknowledged]],
    ['No alarms', 'text-green-600', [acknowledged]],
  ])('shows the button "%s" with the class %s', async (name, color, probes) => {
    renderDashboard(() => probes.map((fields, i) => ({ ...makeConfig(i, `Probe ${i}`, 'critical'), ...fields })));

    expect(await screen.findByRole('button', { name })).toHaveClass(color);
  });

  it('counts acknowledged probes separately, and sorts them between attention and ok', async () => {
    renderDashboard(() => [
      makeConfig(1, 'Probe ok', 'ok'),
      { ...makeConfig(2, 'Probe acknowledged', 'critical'), ...acknowledged },
      makeConfig(3, 'Probe attention', 'attention'),
      { ...makeConfig(4, 'Probe incident', 'critical'), ...acknowledged, alarm: true, incidents: [incident] },
    ]);

    expect(await screen.findByText('1 acknowledged')).toHaveClass('text-gray-500');
    expect(screen.getByText('1 critical')).toBeInTheDocument();
    expect(screen.getAllByText(/^Probe /).map(e => e.textContent)).toEqual([
      'Probe incident', 'Probe attention', 'Probe acknowledged', 'Probe ok',
    ]);
  });

  it.each([
    ['Acknowledge', 'PUT /api/probe-configs/1/acknowledge {"status":"critical"}'],
    ['Undo acknowledgement', 'DELETE /api/probe-configs/2/acknowledge'],
    ['Acknowledge Merged a held PR', 'PUT /api/incidents/7/acknowledge'],
  ])('sends the request for the button %s', async (name, request) => {
    const requests = renderDashboard(() => [
      { ...makeConfig(1, 'Probe alarm', 'critical'), ...alarm },
      { ...makeConfig(2, 'Probe acknowledged', 'critical'), ...acknowledged, alarm: true, incidents: [incident] },
    ]);

    await userEvent.click(await screen.findByRole('button', { name }));

    await waitFor(() => expect(requests).toEqual([request]));
  });

  it('notices a run that finishes in the same second as the click', async () => {
    // The server stores the time of a run without the fraction of the second.
    let lastExecuted = '2024-01-15T12:00:00Z';
    renderDashboard(
      () => [{ ...makeConfig(1, 'Probe', 'ok'), last_executed_at: lastExecuted }],
      () => {
        lastExecuted = new Date(Math.floor(Date.now() / 1000) * 1000).toISOString();
        return Response.json({ status: 'triggered' });
      },
    );

    await userEvent.click(await screen.findByTitle('Rerun'));

    expect(await screen.findByTitle('Running...')).toBeInTheDocument();
    expect(await screen.findByTitle('Rerun', {}, { timeout: 3000 })).toBeInTheDocument();
  });

  it('shows the new status after the server rejects an outdated acknowledgement', async () => {
    let status = 'critical';
    renderDashboard(
      () => [{ ...makeConfig(1, 'Probe alarm', status), condition_status: status, alarm: true }],
      () => {
        status = 'warning';
        return new Response('', { status: 409 });
      },
    );

    await userEvent.click(await screen.findByTitle('Acknowledge'));

    expect(await screen.findByText('1 warning')).toBeInTheDocument();
    expect(screen.queryByText('1 critical')).not.toBeInTheDocument();
  });
});
