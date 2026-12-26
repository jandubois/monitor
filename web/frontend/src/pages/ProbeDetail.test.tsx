import { it, expect, vi, afterEach } from 'vitest';
import { render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ProbeDetail } from './ProbeDetail';
import type { ProbeConfig } from '../api/types';

afterEach(() => {
  vi.unstubAllGlobals();
});

it('shows the probe status from the server, and each result with its own status', async () => {
  const config = { id: 1, name: 'Probe', last_status: 'ok', status: 'critical' } as ProbeConfig;
  const result = { id: 1, status: 'ok', message: 'm', executed_at: '2024-01-15T12:00:00Z' };
  vi.stubGlobal('localStorage', { getItem: () => 'test-token' });
  vi.stubGlobal('fetch', async () => Response.json([result]));

  render(
    <QueryClientProvider client={new QueryClient()}>
      <ProbeDetail config={config} onBack={() => {}} />
    </QueryClientProvider>
  );

  expect(await screen.findByText('ok')).toHaveClass('bg-green-500');
  expect(screen.getByText('critical')).toHaveClass('bg-red-500');
});
