import { it, expect, vi, afterEach } from 'vitest';
import { act, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { api } from './api/client';
import App from './App';

const probe = { id: 12, name: 'Disk probe', probe_type_name: 'debug', enabled: true, interval: '1h', status: 'ok' };

afterEach(() => {
  vi.unstubAllGlobals();
});

// Open the app at the given path with a stubbed server that has one probe. A
// response in overrides replaces the server's response for its URL.
function openApp(path: string, token = 'test-token', overrides: Record<string, () => Response | Promise<Response>> = {}) {
  vi.stubGlobal('localStorage', { getItem: () => null, setItem: () => {}, removeItem: () => {} });
  const requests: string[] = [];
  vi.stubGlobal('fetch', async (url: string) => {
    requests.push(url);
    if (overrides[url]) return overrides[url]();
    if (url === '/api/probe-configs') return Response.json([probe]);
    if (url === '/api/probe-configs/12') return Response.json(probe);
    if (/^\/api\/probe-configs\/\d+$/.test(url)) return new Response('Not found', { status: 404 });
    return Response.json([]);
  });
  if (token) api.setToken(token);
  else api.clearToken();
  history.replaceState(null, '', path);
  render(<App />);
  return requests;
}

const findDashboard = () => screen.findByRole('heading', { name: /^Monitor Dashboard/ });
const findProbe = () => screen.findByRole('heading', { name: 'Disk probe' });

it('opens a probe from its URL', async () => {
  openApp('/probes/12');

  expect(await findProbe()).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: /Back to Dashboard/ }));
  expect(await findDashboard()).toBeInTheDocument();
  expect(location.pathname).toBe('/');
});

it.each([
  ['/probes/99', 'Probe 99 not found.'],
  ['/probes/abc', 'Probe abc not found.'],
  ['/probes/12', 'API error: 500'],
])('shows a message and a way back at %s: %s', async (path, message) => {
  openApp(path, 'test-token', message.includes('500')
    ? { '/api/probe-configs/12': () => new Response('', { status: 500 }) }
    : {});

  // The query client retries a failed request after a second.
  expect(await screen.findByText(message, {}, { timeout: 3000 })).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: /Back to Dashboard/ }));
  expect(await findDashboard()).toBeInTheDocument();
  expect(location.pathname).toBe('/');
});

it('gives a clicked probe its URL, and follows Back and Forward', async () => {
  let answer = () => {};
  const answered = new Promise<void>(resolve => { answer = resolve; });
  openApp('/', 'test-token', { '/api/probe-configs/12': () => answered.then(() => Response.json(probe)) });

  await userEvent.click(await screen.findByRole('button', { name: 'Details' }));
  expect(screen.getByRole('heading', { name: 'Disk probe' })).toBeInTheDocument();
  expect(location.pathname).toBe('/probes/12');
  answer();

  act(() => history.back());
  expect(await findDashboard()).toBeInTheDocument();
  expect(location.pathname).toBe('/');

  act(() => history.forward());
  expect(await findProbe()).toBeInTheDocument();
  expect(location.pathname).toBe('/probes/12');
});

it('opens the failure log at /failures, and leaves it on Escape', async () => {
  openApp('/failures');

  expect(await screen.findByRole('heading', { name: 'Failure Log' })).toBeInTheDocument();
  await userEvent.keyboard('{Escape}');
  expect(await findDashboard()).toBeInTheDocument();
  expect(location.pathname).toBe('/');
});

it('shows the dashboard at an unknown path', async () => {
  openApp('/nowhere');

  expect(await findDashboard()).toBeInTheDocument();
});

it('keeps the URL during login, and then opens its page', async () => {
  const requests = openApp('/probes/12', '');

  await userEvent.type(screen.getByLabelText('API Token'), 'test-token');
  expect(location.pathname).toBe('/probes/12');
  expect(requests).toEqual([]);
  await userEvent.click(screen.getByRole('button', { name: 'Sign In' }));

  expect(await findProbe()).toBeInTheDocument();
  expect(location.pathname).toBe('/probes/12');
});
