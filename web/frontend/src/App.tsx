import { useState, useEffect } from 'react';
import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query';
import { api } from './api/client';
import { Login } from './pages/Login';
import { Dashboard } from './pages/Dashboard';
import { ProbeDetail } from './pages/ProbeDetail';
import { Failures } from './pages/Failures';
import type { ProbeConfig } from './api/types';

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: 1,
      refetchOnWindowFocus: false,
    },
  },
});

interface Page {
  path: string;
  config?: ProbeConfig;
}

interface ProbePageProps {
  id: string;
  loadedConfig?: ProbeConfig;
  onBack: () => void;
}

function ProbePage({ id, loadedConfig, onBack }: ProbePageProps) {
  const isNumber = /^\d+$/.test(id);
  const { data: config, error } = useQuery({
    queryKey: ['probeConfig', Number(id)],
    queryFn: () => api.getProbeConfig(Number(id)),
    initialData: loadedConfig,
    enabled: isNumber,
    gcTime: 0, // ProbeDetail uses the same query, and needs it dropped when the page closes.
  });

  if (config) {
    return <ProbeDetail config={config} onBack={onBack} />;
  }

  if (isNumber && !error) {
    return <div className="p-6 text-gray-500">Loading...</div>;
  }

  return (
    <div className="p-6">
      <button
        onClick={onBack}
        className="mb-4 text-blue-600 hover:text-blue-800 flex items-center gap-1"
      >
        &larr; Back to Dashboard
      </button>
      <p className="text-gray-700">
        {!error || error.message === 'API error: 404' ? `Probe ${id} not found.` : error.message}
      </p>
    </div>
  );
}

function App() {
  const [authenticated, setAuthenticated] = useState(false);
  const [page, setPage] = useState<Page>({ path: location.pathname });
  const [loading, setLoading] = useState(() => !!api.getToken());

  useEffect(() => {
    const token = api.getToken();
    if (token) {
      api.getStatus()
        .then(() => setAuthenticated(true))
        .catch(() => api.clearToken())
        .finally(() => setLoading(false));
    }
  }, []);

  useEffect(() => {
    const handlePopState = () => setPage({ path: location.pathname });
    window.addEventListener('popstate', handlePopState);
    return () => window.removeEventListener('popstate', handlePopState);
  }, []);

  if (loading) {
    return (
      <div className="min-h-screen flex items-center justify-center bg-gray-100">
        <div className="text-gray-500">Loading...</div>
      </div>
    );
  }

  if (!authenticated) {
    return <Login onLogin={() => setAuthenticated(true)} />;
  }

  const navigate = (path: string, config?: ProbeConfig) => {
    history.pushState(null, '', path);
    setPage({ path, config });
  };

  const probeId = page.path.match(/^\/probes\/([^/]+)$/)?.[1];

  return (
    <QueryClientProvider client={queryClient}>
      <div className="min-h-screen bg-gray-100">
        {probeId ? (
          <ProbePage
            key={probeId}
            id={probeId}
            loadedConfig={page.config}
            onBack={() => navigate('/')}
          />
        ) : page.path === '/failures' ? (
          <Failures
            onBack={() => navigate('/')}
            onProbeClick={(configId) => navigate(`/probes/${configId}`)}
          />
        ) : (
          <Dashboard
            onProbeClick={(config) => navigate(`/probes/${config.id}`, config)}
            onFailuresClick={() => navigate('/failures')}
          />
        )}
      </div>
    </QueryClientProvider>
  );
}

export default App;
