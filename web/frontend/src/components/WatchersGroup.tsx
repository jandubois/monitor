import { useState } from 'react';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { api } from '../api/client';
import type { Watcher, WatcherEvent } from '../api/types';

export function WatchersGroup() {
  const queryClient = useQueryClient();
  const [expandedWatcher, setExpandedWatcher] = useState<number | null>(null);

  const { data: watchers } = useQuery({
    queryKey: ['watchers'],
    queryFn: () => api.getWatchers(),
    refetchInterval: 30000,
  });

  // Calculate if there are actions required
  const pendingApprovals = watchers?.filter(w => !w.approved).length || 0;
  const totalUnacknowledged = watchers?.reduce((sum, w) => sum + w.open_events, 0) || 0;
  const hasActionsRequired = pendingApprovals > 0 || totalUnacknowledged > 0;

  // Track user's explicit collapse preference; null means "use default behavior"
  const [userCollapsed, setUserCollapsed] = useState<boolean | null>(null);

  // Effective collapsed state: user preference wins, otherwise expand if actions
  // required, or while the user looks at a watcher's events
  const isCollapsed = userCollapsed ?? !(hasActionsRequired || expandedWatcher !== null);

  // Fetch events for expanded watcher
  const { data: watcherEvents } = useQuery({
    queryKey: ['watcherEvents', expandedWatcher],
    queryFn: () => expandedWatcher ? api.getWatcherEvents(expandedWatcher) : Promise.resolve([]),
    enabled: !!expandedWatcher,
    refetchInterval: 30000,
  });

  // Show all open events, and fill up to 10 rows with history
  const openEvents = watcherEvents?.filter(e => !e.acknowledged) || [];
  const history = watcherEvents?.filter(e => e.acknowledged) || [];
  const shownEvents = [...openEvents, ...history].slice(0, Math.max(10, openEvents.length));

  // Fetch probe configs to find watcher-health probes
  const { data: probeConfigs } = useQuery({
    queryKey: ['probeConfigs'],
    queryFn: () => api.getProbeConfigs(),
  });

  // Refresh the status of all watchers immediately. The meta-watcher checks all
  // of them when any of its watcher-health probes is triggered.
  const triggerWatcherHealthCheck = async () => {
    const healthProbe = probeConfigs?.find(c => c.probe_type_name === 'watcher-health' && c.enabled);
    if (healthProbe) {
      try {
        await api.triggerProbe(healthProbe.id);
      } catch {
        // Ignore errors - probes will run on schedule anyway
      }
    }
    // Give the check time to complete, then refresh queries
    setTimeout(() => {
      queryClient.invalidateQueries({ queryKey: ['probeConfigs'] });
      queryClient.invalidateQueries({ queryKey: ['watchers'] });
      queryClient.invalidateQueries({ queryKey: ['status'] });
    }, 2000);
  };

  const pauseWatcherMutation = useMutation({
    mutationFn: ({ id, paused }: { id: number; paused: boolean }) => api.setWatcherPaused(id, paused),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['probeConfigs'] });
      queryClient.invalidateQueries({ queryKey: ['watchers'] });
      queryClient.invalidateQueries({ queryKey: ['status'] });
      triggerWatcherHealthCheck();
    },
  });

  const approveWatcherMutation = useMutation({
    mutationFn: (id: number) => api.approveWatcher(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['watchers'] });
      queryClient.invalidateQueries({ queryKey: ['status'] });
      queryClient.invalidateQueries({ queryKey: ['watcherEvents'] });
      triggerWatcherHealthCheck();
    },
  });

  const deleteWatcherMutation = useMutation({
    mutationFn: (id: number) => api.deleteWatcher(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['watchers'] });
      queryClient.invalidateQueries({ queryKey: ['probeConfigs'] });
      queryClient.invalidateQueries({ queryKey: ['watcherEvents'] });
    },
  });

  // Acknowledge one event. If all is set, also acknowledge the watcher's older events.
  // Returns the number of acknowledged events.
  const acknowledgeMutation = useMutation({
    mutationFn: async ({ watcherId, eventId, all }: { watcherId: number; eventId: number; all: boolean }) => {
      if (all) {
        return (await api.acknowledgeWatcherEvents(watcherId, eventId)).acknowledged;
      }
      await api.acknowledgeWatcherEvent(eventId);
      return 1;
    },
    onSuccess: (count, { watcherId, eventId, all }) => {
      // Subtract the count, so that an event that arrived meanwhile stays counted
      queryClient.setQueryData<Watcher[]>(['watchers'], old => old?.map(w =>
        w.id === watcherId ? { ...w, open_events: Math.max(0, w.open_events - count) } : w
      ));
      queryClient.setQueryData<WatcherEvent[]>(['watcherEvents', watcherId], old => old?.map(e =>
        e.id === eventId || (all && e.id < eventId) ? { ...e, acknowledged: true } : e
      ));
      queryClient.invalidateQueries({ queryKey: ['watchers'] });
      queryClient.invalidateQueries({ queryKey: ['watcherEvents'] });
      triggerWatcherHealthCheck();
    },
  });

  if (!watchers?.length) {
    return null;
  }

  return (
    <div className="bg-white rounded-lg shadow border border-gray-200 overflow-hidden">
      <button
        onClick={() => setUserCollapsed(!isCollapsed)}
        className="w-full px-4 py-3 flex items-center gap-3 bg-gray-200 hover:bg-gray-300 transition-colors"
      >
        <svg
          className={`w-5 h-5 text-gray-500 transition-transform ${isCollapsed ? '' : 'rotate-90'}`}
          fill="none"
          stroke="currentColor"
          viewBox="0 0 24 24"
        >
          <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M9 5l7 7-7 7" />
        </svg>
        <h2 className="text-lg font-semibold text-gray-700">Watchers</h2>
        <div className="flex items-center gap-2 text-xs">
          {pendingApprovals > 0 && (
            <span className="px-2 py-0.5 rounded bg-orange-100 text-orange-700 font-medium">
              {pendingApprovals} pending approval
            </span>
          )}
          {totalUnacknowledged > 0 && (
            <span className="px-2 py-0.5 rounded bg-red-100 text-red-700 font-medium">
              {totalUnacknowledged} warning{totalUnacknowledged > 1 ? 's' : ''} to acknowledge
            </span>
          )}
          {(() => {
            const healthyCount = watchers.filter(w => w.approved && w.healthy && !w.paused).length;
            const pausedCount = watchers.filter(w => w.paused).length;
            return (
              <>
                {healthyCount > 0 && (
                  <span className="px-2 py-0.5 text-green-600">{healthyCount} healthy</span>
                )}
                {pausedCount > 0 && (
                  <span className="px-2 py-0.5 text-gray-400">{pausedCount} paused</span>
                )}
              </>
            );
          })()}
        </div>
      </button>

      {!isCollapsed && (
        <div className="divide-y divide-gray-300">
          {watchers.map((w) => (
            <div key={w.id} className={`bg-white ${w.paused ? 'opacity-50' : ''}`}>
              <div className="px-4 py-3 flex items-center justify-between">
                <div className="flex items-center gap-2">
                  <button
                    onClick={() => setExpandedWatcher(expandedWatcher === w.id ? null : w.id)}
                    className="text-gray-400 hover:text-gray-600"
                  >
                    <svg
                      className={`w-4 h-4 transition-transform ${expandedWatcher === w.id ? 'rotate-90' : ''}`}
                      fill="none"
                      stroke="currentColor"
                      viewBox="0 0 24 24"
                    >
                      <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M9 5l7 7-7 7" />
                    </svg>
                  </button>
                  <span className="font-medium">{w.name}</span>
                  {w.version && <span className="text-gray-400 text-sm">v{w.version}</span>}
                  {w.approved && (
                    <span className={`text-xs px-2 py-0.5 rounded ${w.healthy ? 'bg-green-100 text-green-700' : 'bg-red-100 text-red-700'}`}>
                      {w.healthy ? 'healthy' : 'unhealthy'}
                    </span>
                  )}
                  {!w.approved && (
                    <span className="text-xs px-2 py-0.5 rounded bg-orange-100 text-orange-700">
                      pending approval
                    </span>
                  )}
                  {w.approved && w.paused && (
                    <span className="text-xs px-2 py-0.5 rounded bg-gray-200 text-gray-500">
                      paused
                    </span>
                  )}
                  {w.open_events > 0 && (
                    <span className="text-xs px-2 py-0.5 rounded bg-red-100 text-red-700 font-medium">
                      {w.open_events} warning{w.open_events > 1 ? 's' : ''}
                    </span>
                  )}
                  <span className="text-sm text-gray-500">
                    {w.probe_type_count} types, {w.config_count} configs
                  </span>
                </div>
                <div className="flex gap-2">
                  {!w.approved ? (
                    <button
                      onClick={() => approveWatcherMutation.mutate(w.id)}
                      className="text-sm px-2 py-1 rounded text-green-600 hover:text-green-800"
                      title="Approve watcher"
                    >
                      Approve
                    </button>
                  ) : (
                    <button
                      onClick={() => pauseWatcherMutation.mutate({ id: w.id, paused: !w.paused })}
                      className={`text-sm px-2 py-1 rounded ${w.paused ? 'text-green-600 hover:text-green-800' : 'text-yellow-600 hover:text-yellow-800'}`}
                      title={w.paused ? 'Resume notifications' : 'Pause notifications'}
                    >
                      {w.paused ? 'Resume' : 'Pause'}
                    </button>
                  )}
                  <button
                    onClick={() => {
                      if (confirm(`Delete watcher "${w.name}" and all its probe data?`)) {
                        deleteWatcherMutation.mutate(w.id);
                      }
                    }}
                    className="text-red-600 hover:text-red-800 text-sm"
                  >
                    Delete
                  </button>
                </div>
              </div>

              {expandedWatcher === w.id && (
                <div className="border-t border-gray-200 bg-gray-50 px-4 py-3 ml-6">
                  <div className="flex items-center justify-between mb-2">
                    <h4 className="text-sm font-medium text-gray-700">Recent Events</h4>
                    {w.open_events > 1 && !!watcherEvents?.length && (
                      <button
                        onClick={() => acknowledgeMutation.mutate({
                          watcherId: w.id,
                          eventId: Math.max(...watcherEvents.map(e => e.id)),
                          all: true,
                        })}
                        disabled={acknowledgeMutation.isPending}
                        className="text-xs text-blue-600 hover:text-blue-800 disabled:opacity-50"
                      >
                        {acknowledgeMutation.isPending && acknowledgeMutation.variables.all ? 'Acknowledging…' : 'Acknowledge All'}
                      </button>
                    )}
                  </div>
                  {acknowledgeMutation.isError && acknowledgeMutation.variables.watcherId === w.id && (
                    <p className="text-sm text-red-600 mb-2">Failed to acknowledge: {acknowledgeMutation.error.message}</p>
                  )}
                  {watcherEvents?.length === 0 ? (
                    <p className="text-sm text-gray-500">No events recorded</p>
                  ) : (
                    <div className="space-y-2">
                      {shownEvents.map((event) => (
                        <div
                          key={event.id}
                          className={`text-sm p-2 rounded border ${
                            event.acknowledged
                              ? 'bg-white border-gray-200'
                              : 'bg-yellow-50 border-yellow-200'
                          }`}
                        >
                          <div className="flex items-center justify-between">
                            <div className="flex items-center gap-2">
                              <span className={`text-xs px-1.5 py-0.5 rounded font-medium ${
                                event.severity === 'error'
                                  ? 'bg-red-100 text-red-700'
                                  : event.severity === 'warning'
                                    ? 'bg-yellow-100 text-yellow-700'
                                    : 'bg-blue-100 text-blue-700'
                              }`}>
                                {event.event_type.replace(/_/g, ' ')}
                              </span>
                              <span className="text-gray-600">{event.summary}</span>
                            </div>
                            <div className="flex items-center gap-2">
                              <span className="text-xs text-gray-400">
                                {new Date(event.timestamp).toLocaleString()}
                              </span>
                              {!event.acknowledged && (
                                <button
                                  onClick={() => acknowledgeMutation.mutate({ watcherId: w.id, eventId: event.id, all: false })}
                                  disabled={acknowledgeMutation.isPending}
                                  className="text-xs text-blue-600 hover:text-blue-800 disabled:opacity-50"
                                >
                                  {acknowledgeMutation.isPending && !acknowledgeMutation.variables.all && acknowledgeMutation.variables.eventId === event.id
                                    ? 'Acknowledging…'
                                    : 'Acknowledge'}
                                </button>
                              )}
                            </div>
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              )}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
