import { describe, it, expect, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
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

describe('ProbeRow acknowledgement', () => {
  const incident = { id: 7, key: 'k', summary: 'Merged a held PR', first_seen_at: '2024-01-15T12:00:00Z' };
  const alarm = { status: 'critical', condition_status: 'critical', alarm: true } as const;
  const acknowledged = { status: 'critical', condition_status: 'critical', acknowledged: true } as const;

  it.each<[string, Partial<ProbeConfig>, string[], 'dot' | 'ring']>([
    ['an unacknowledged alarm', alarm, ['Acknowledge'], 'dot'],
    ['an acknowledged alarm', acknowledged, ['Undo acknowledgement'], 'ring'],
    ['an acknowledged alarm and an open incident', { ...acknowledged, alarm: true, incidents: [incident] }, ['Undo acknowledgement'], 'dot'],
    ['an acknowledged alarm and an open incident, with a paused watcher', { ...acknowledged, incidents: [incident] }, ['Undo acknowledgement'], 'dot'],
    ['only an open incident', { ...alarm, condition_status: 'ok', incidents: [incident] }, [], 'dot'],
    ['a paused probe', { ...acknowledged, enabled: false }, [], 'dot'],
  ])('shows the buttons, dot and tag for %s', (_name, overrides, buttons, marker) => {
    const { container } = render(<ProbeRow config={makeConfig(overrides)} />);

    const titles = screen.getAllByRole('button').map(b => b.title);
    expect(titles.filter(t => /acknowledge/i.test(t))).toEqual(buttons);
    expect(titles.indexOf('Details')).toBe(buttons.length);
    expect(container.querySelectorAll('.bg-red-500')).toHaveLength(marker === 'dot' ? 1 : 0);
    expect(container.querySelectorAll('.border-red-500')).toHaveLength(marker === 'ring' ? 1 : 0);
    expect(screen.queryAllByText('acknowledged')).toHaveLength(marker === 'ring' ? 1 : 0);
  });

  it('does not offer to acknowledge an ok probe', () => {
    render(<ProbeRow config={makeConfig({ status: 'ok', condition_status: 'ok' })} />);

    expect(screen.queryByTitle(/acknowledge/i)).not.toBeInTheDocument();
  });

  it('sends the status of the condition when an incident is open too', async () => {
    const onAcknowledge = vi.fn();
    render(<ProbeRow config={makeConfig({ ...alarm, condition_status: 'warning', incidents: [incident] })} onAcknowledge={onAcknowledge} />);

    await userEvent.click(screen.getByTitle('Acknowledge'));

    expect(onAcknowledge).toHaveBeenCalledExactlyOnceWith('warning');
  });

  it('acknowledges the incident on the clicked line', async () => {
    const onAcknowledgeIncident = vi.fn();
    const incidents = [incident, { ...incident, id: 8, summary: 'Failed write' }];
    render(<ProbeRow config={makeConfig({ ...alarm, incidents })} onAcknowledgeIncident={onAcknowledgeIncident} />);

    await userEvent.click(screen.getByRole('button', { name: 'Acknowledge Failed write' }));

    expect(onAcknowledgeIncident).toHaveBeenCalledExactlyOnceWith(8);
  });

  it.each([
    ['https://example.com/a', 'https://example.com/a'],
    ['http://example.com/a', 'http://example.com/a'],
    ['javascript:alert(1)', undefined],
    ['/relative', undefined],
    [undefined, undefined],
  ])('shows the incident summary as plain text, and links the URL %s to %s', (url, href) => {
    render(<ProbeRow config={makeConfig({ ...alarm, incidents: [{ ...incident, summary: '<b>*Merged*</b>', url }] })} />);

    expect(screen.getByText('<b>*Merged*</b>')).toBeInTheDocument();
    const links = screen.queryAllByRole<HTMLAnchorElement>('link');
    expect(links.map(a => [a.getAttribute('href'), a.target])).toEqual(href ? [[href, '_blank']] : []);
  });
});
