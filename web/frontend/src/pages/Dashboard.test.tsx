import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { api } from '../api/client';
import { Dashboard } from './Dashboard';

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
    vi.stubGlobal('localStorage', { getItem: () => null, setItem: () => {} });
    vi.stubGlobal('fetch', async (url: string) =>
      Response.json(url === '/api/probe-configs' ? configs : []));
    api.setToken('test-token');

    render(
      <QueryClientProvider client={new QueryClient()}>
        <Dashboard onProbeClick={() => {}} onFailuresClick={() => {}} />
      </QueryClientProvider>
    );

    expect(await screen.findByText('11 attention')).toHaveClass('text-blue-600');
    expect(screen.getAllByText(/^Probe /).map(e => e.textContent)).toEqual([
      'Probe unknown', 'Probe reviews', 'Probe conflicts', 'Probe ok',
    ]);
  });
});
