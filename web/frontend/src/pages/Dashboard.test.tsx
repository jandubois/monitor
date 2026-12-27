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
// requests that change something. The respond callback supplies their response,
// and lists holds the server's other lists by URL.
function renderDashboard(
  getConfigs: () => object[],
  respond: () => Response | Promise<Response> = () => Response.json({}),
  lists: Record<string, object[]> = {},
) {
  const requests: string[] = [];
  vi.stubGlobal('localStorage', { getItem: () => null, setItem: () => {} });
  vi.stubGlobal('fetch', async (url: string, { method, body }: RequestInit) => {
    if (method) {
      requests.push([method, url, body].filter(Boolean).join(' '));
      return respond();
    }
    return Response.json(url === '/api/probe-configs' ? getConfigs() : lists[url] ?? []);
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

  describe('watcher events', () => {
    const makeEvents = (firstId: number, count: number, acknowledged: boolean) =>
      Array.from({ length: count }, (_, i) => ({
        id: firstId - i,
        event_type: acknowledged ? 'registered' : 'token_changed',
        severity: acknowledged ? 'info' : 'warning',
        summary: `Event ${firstId - i}`,
        timestamp: '2024-01-15T12:00:00Z',
        acknowledged,
      }));
    const healthProbe = { probe_type_name: 'watcher-health' };
    const configs = [
      { ...makeConfig(6, 'Monitor: old', 'ok'), ...healthProbe, enabled: false },
      { ...makeConfig(7, 'Monitor: nas', 'ok'), ...healthProbe },
      { ...makeConfig(8, 'Monitor: mac', 'ok'), ...healthProbe },
    ];
    const acknowledgeButtons = () => screen.queryAllByRole('button', { name: /^Acknowledg/ }).map(b => b.textContent);

    // Render the dashboard with one watcher and show its events.
    async function showEvents(openCount: number, events: object[], respond?: () => Response | Promise<Response>) {
      const requests = renderDashboard(() => configs, respond, {
        '/api/watchers': [{ id: 1, name: 'nas', approved: true, healthy: true, open_events: openCount }],
        '/api/watchers/1/events': events,
      });
      await userEvent.click((await screen.findByText('nas')).previousElementSibling!);
      await screen.findAllByText(/^Event /);
      return requests;
    }

    it('shows all open events, and history without buttons up to 10 rows', async () => {
      await showEvents(2, [...makeEvents(2, 2, false), ...makeEvents(20, 12, true)]);

      expect(screen.getByText('2 warnings to acknowledge')).toBeInTheDocument();
      expect(screen.getByText('2 warnings')).toBeInTheDocument();
      expect(screen.getAllByText(/^Event /)).toHaveLength(10);
      expect(acknowledgeButtons()).toEqual(['Acknowledge All', 'Acknowledge', 'Acknowledge']);
    });

    it('shows more than 10 rows if more events are open', async () => {
      await showEvents(12, [...makeEvents(12, 12, false), ...makeEvents(20, 1, true)]);

      expect(screen.getAllByText(/^Event /)).toHaveLength(12);
    });

    it.each([
      ['no count', 2, null],
      ['the count of events that arrived meanwhile', 3, '1 warning to acknowledge'],
    ])('acknowledges all events with one request, and then shows %s', async (_name, openCount, badge) => {
      const events = [...makeEvents(2, 2, false), ...makeEvents(20, 1, true)];
      const requests = await showEvents(openCount, events, () => {
        // The server doesn't answer any reload, so only this response can change the page.
        vi.stubGlobal('fetch', async (url: string, { method }: RequestInit) => {
          if (!method) return new Promise(() => {});
          requests.push(`${method} ${url}`);
          return Response.json({});
        });
        return Response.json({ acknowledged: 2 });
      });

      await userEvent.click(screen.getByRole('button', { name: 'Acknowledge All' }));

      await waitFor(() => expect(screen.queryByText(/to acknowledge$/)?.textContent ?? null).toBe(badge));
      expect(acknowledgeButtons()).toEqual([]);
      expect(screen.getByText('Event 20')).toBeInTheDocument();
      await new Promise(resolve => setTimeout(resolve, 50)); // Time for requests that shouldn't come
      expect(requests).toEqual([
        'PUT /api/watchers/1/events/acknowledge {"up_to_id":20}',
        'POST /api/probe-configs/7/run',
      ]);
    });

    it('shows the error of a failed acknowledgement until the next attempt', async () => {
      let answer: (response: Response) => void = () => {};
      const requests = await showEvents(2, makeEvents(2, 2, false), () => new Promise(resolve => { answer = resolve; }));

      await userEvent.click(screen.getAllByRole('button', { name: 'Acknowledge' })[1]);
      expect(acknowledgeButtons()).toEqual(['Acknowledge All', 'Acknowledge', 'Acknowledging…']);
      for (const button of screen.getAllByRole('button', { name: /^Acknowledg/ })) {
        expect(button).toBeDisabled();
      }

      answer(new Response('', { status: 500 }));
      expect(await screen.findByText('Failed to acknowledge: API error: 500')).toBeInTheDocument();
      expect(screen.getByText('2 warnings to acknowledge')).toBeInTheDocument();

      await userEvent.click(screen.getAllByRole('button', { name: 'Acknowledge' })[1]);
      expect(screen.queryByText('Failed to acknowledge: API error: 500')).not.toBeInTheDocument();
      expect(requests).toEqual(Array(2).fill('PUT /api/watcher-events/1/acknowledge'));
    });
  });
});
