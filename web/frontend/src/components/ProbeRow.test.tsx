import { describe, it, expect } from 'vitest';
import { render, screen } from '@testing-library/react';
import { ProbeRow } from './ProbeRow';
import type { ProbeConfig } from '../api/types';

function makeConfig(overrides: Partial<ProbeConfig> = {}): ProbeConfig {
  return {
    id: 1,
    probe_type_id: 1,
    probe_type_name: 'test-probe',
    name: 'Test Probe',
    enabled: true,
    arguments: {},
    interval: '1h',
    timeout_seconds: 60,
    notification_channels: [],
    created_at: '2024-01-01T00:00:00Z',
    updated_at: null,
    ...overrides,
  };
}

describe('ProbeRow overdue display', () => {
  const nextRunAt = '2024-01-15T12:00:00Z'; // in the past

  it('shows an overdue probe', () => {
    render(<ProbeRow config={makeConfig({ next_run_at: nextRunAt, overdue: true })} />);

    expect(screen.getByText('overdue')).toBeInTheDocument();
    expect(screen.getByText('| overdue')).toHaveClass('text-orange-600');
  });

  it('shows a late probe that is not overdue as pending', () => {
    render(<ProbeRow config={makeConfig({ next_run_at: nextRunAt })} />);

    expect(screen.queryByText('overdue')).not.toBeInTheDocument();
    expect(screen.getByText('| pending')).not.toHaveClass('text-orange-600');
  });

  it('does not show overdue badge when paused', () => {
    render(<ProbeRow config={makeConfig({ next_run_at: nextRunAt, enabled: false })} />);

    expect(screen.queryByText('overdue')).not.toBeInTheDocument();
    expect(screen.getByText('paused')).toBeInTheDocument();
  });

  it('does not show overdue badge when running', () => {
    render(<ProbeRow config={makeConfig({ next_run_at: nextRunAt, overdue: true })} isRunning={true} />);

    expect(screen.queryByText('overdue')).not.toBeInTheDocument();
    expect(screen.getByText('| running')).toBeInTheDocument();
  });
});

describe('ProbeRow status color', () => {
  it.each([
    ['attention', 'bg-blue-500'],
    ['warning', 'bg-yellow-500'],
    ['critical', 'bg-red-500'],
  ] as const)('shows the status %s from the server', (status, color) => {
    const { container } = render(<ProbeRow config={makeConfig({ last_status: 'ok', status })} />);

    expect(container.querySelector(`.${color}`)).toBeInTheDocument();
  });
});
