import { useState, useEffect, useMemo } from 'react';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { api } from '../api/client';
import { ProbeRow } from '../components/ProbeRow';
import { ProbeConfigForm } from '../components/ProbeConfigForm';
import { WatchersGroup } from '../components/WatchersGroup';
import { isAcknowledged } from '../utils/alarms';
import { COLOR_PALETTE, getColorByIndex } from '../utils/keywordColors';
import type { ProbeConfig, ProbeStatus } from '../api/types';

const COLLAPSED_GROUPS_KEY = 'dashboard-collapsed-groups';

interface DashboardProps {
  onProbeClick: (config: ProbeConfig) => void;
  onFailuresClick: () => void;
}

export function Dashboard({ onProbeClick, onFailuresClick }: DashboardProps) {
  const [showForm, setShowForm] = useState(false);
  const [editingConfig, setEditingConfig] = useState<ProbeConfig | null>(null);
  const [keywordFilter, setKeywordFilter] = useState('');
  const [selectedKeyword, setSelectedKeyword] = useState<string>('');
  const [groupBy, setGroupBy] = useState<'group' | 'watcher'>('group');
  const [focusedGroup, setFocusedGroup] = useState<string | null>(null);
  const [showManageModal, setShowManageModal] = useState<'groups' | 'keywords' | null>(null);
  const [runningProbes, setRunningProbes] = useState<Set<number>>(new Set());
  const [collapsedGroups, setCollapsedGroups] = useState<Set<string>>(() => {
    try {
      const saved = localStorage.getItem(COLLAPSED_GROUPS_KEY);
      return saved ? new Set(JSON.parse(saved)) : new Set();
    } catch {
      return new Set();
    }
  });
  const queryClient = useQueryClient();

  useEffect(() => {
    localStorage.setItem(COLLAPSED_GROUPS_KEY, JSON.stringify([...collapsedGroups]));
  }, [collapsedGroups]);

  const toggleGroup = (group: string) => {
    setCollapsedGroups(prev => {
      const next = new Set(prev);
      if (next.has(group)) {
        next.delete(group);
      } else {
        next.add(group);
      }
      return next;
    });
  };

  const { data: status } = useQuery({
    queryKey: ['status'],
    queryFn: () => api.getStatus(),
    refetchInterval: 10000,
  });

  // Update browser title when server name is loaded
  useEffect(() => {
    if (status?.server_name) {
      document.title = `Monitor Dashboard on ${status.server_name}`;
    }
  }, [status?.server_name]);

  const { data: configs, isLoading } = useQuery({
    queryKey: ['probeConfigs'],
    queryFn: () => api.getProbeConfigs(),
    refetchInterval: 30000,
  });

  const { data: recentFailures } = useQuery({
    queryKey: ['recentFailures'],
    queryFn: () => api.getResults({ status: ['critical', 'unknown', 'warning'], limit: 10 }),
    refetchInterval: 10000,
  });

  const { data: watchers } = useQuery({
    queryKey: ['watchers'],
    queryFn: () => api.getWatchers(),
    refetchInterval: 30000,
  });

  // Map watcher names to status colors
  const watcherStatusColors = useMemo(() => {
    const colors: Record<string, string> = {};
    watchers?.forEach(w => {
      if (!w.approved) {
        colors[w.name] = 'text-orange-600';
      } else if (w.paused) {
        colors[w.name] = 'text-gray-400';
      } else if (w.healthy) {
        colors[w.name] = 'text-green-600';
      } else {
        colors[w.name] = 'text-red-600';
      }
    });
    return colors;
  }, [watchers]);

  const { data: keywordColors = {} } = useQuery({
    queryKey: ['keywordColors'],
    queryFn: () => api.getKeywordColors(),
  });

  // Mark a probe as running and poll for completion
  const trackRunningProbe = (id: number) => {
    setRunningProbes(prev => new Set(prev).add(id));

    const pollForResult = async () => {
      const startTime = Date.now();
      for (let i = 0; i < 30; i++) {
        await new Promise(r => setTimeout(r, 1000));
        await queryClient.refetchQueries({ queryKey: ['probeConfigs'] });
        const configs = queryClient.getQueryData<ProbeConfig[]>(['probeConfigs']);
        const config = configs?.find(c => c.id === id);
        if (config?.last_executed_at) {
          const lastRun = new Date(config.last_executed_at).getTime();
          if (lastRun > startTime) {
            setRunningProbes(prev => {
              const next = new Set(prev);
              next.delete(id);
              return next;
            });
            return;
          }
        }
      }
      setRunningProbes(prev => {
        const next = new Set(prev);
        next.delete(id);
        return next;
      });
    };
    pollForResult();
  };

  const rerunMutation = useMutation({
    mutationFn: (id: number) => api.triggerProbe(id),
    onMutate: (id) => {
      trackRunningProbe(id);
    },
    onError: (_error, id) => {
      setRunningProbes(prev => {
        const next = new Set(prev);
        next.delete(id);
        return next;
      });
    },
  });

  const pauseToggleMutation = useMutation({
    mutationFn: ({ id, enabled }: { id: number; enabled: boolean }) =>
      api.setProbeEnabled(id, enabled),
    onMutate: ({ id, enabled }) => {
      if (enabled) {
        trackRunningProbe(id);
      }
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['probeConfigs'] });
    },
    onError: (_error, { id, enabled }) => {
      if (enabled) {
        setRunningProbes(prev => {
          const next = new Set(prev);
          next.delete(id);
          return next;
        });
      }
    },
  });

  const deleteMutation = useMutation({
    mutationFn: (id: number) => api.deleteProbeConfig(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['probeConfigs'] });
    },
  });

  // Refetch after an error too, because a 409 means that the probe's status has changed.
  const refetchConfigs = () => queryClient.invalidateQueries({ queryKey: ['probeConfigs'] });

  const acknowledgeMutation = useMutation({
    mutationFn: ({ id, status }: { id: number; status: ProbeStatus }) =>
      api.acknowledgeProbe(id, status),
    onSettled: refetchConfigs,
  });

  const unacknowledgeMutation = useMutation({
    mutationFn: (id: number) => api.unacknowledgeProbe(id),
    onSettled: refetchConfigs,
  });

  const acknowledgeIncidentMutation = useMutation({
    mutationFn: (id: number) => api.acknowledgeIncident(id),
    onSettled: refetchConfigs,
  });

  const renameGroupMutation = useMutation({
    mutationFn: ({ oldName, newName }: { oldName: string; newName: string }) =>
      api.renameGroup(oldName, newName),
    onSuccess: (_data, { oldName, newName }) => {
      queryClient.invalidateQueries({ queryKey: ['probeConfigs'] });
      // Update collapsed state if group was renamed
      if (collapsedGroups.has(oldName)) {
        setCollapsedGroups(prev => {
          const next = new Set(prev);
          next.delete(oldName);
          if (newName) next.add(newName);
          return next;
        });
      }
    },
  });

  const renameKeywordMutation = useMutation({
    mutationFn: ({ oldName, newName }: { oldName: string; newName: string }) =>
      api.renameKeyword(oldName, newName),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['probeConfigs'] });
      queryClient.invalidateQueries({ queryKey: ['keywordColors'] });
    },
  });

  const setKeywordColorMutation = useMutation({
    mutationFn: ({ keyword, colorIndex }: { keyword: string; colorIndex: number }) =>
      api.setKeywordColor(keyword, colorIndex),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['keywordColors'] });
    },
  });

  // Collect all unique keywords for the dropdown
  const allKeywords = useMemo(() => {
    const keywords = new Set<string>();
    configs?.forEach(config => {
      config.keywords?.forEach(k => keywords.add(k));
    });
    return Array.from(keywords).sort();
  }, [configs]);

  // Filter by text filter and selected keyword, then sort, then group
  const filteredConfigs = configs?.filter(config => {
    // Filter by selected keyword (exact match)
    if (selectedKeyword && !config.keywords?.includes(selectedKeyword)) {
      return false;
    }
    // Filter by text search
    if (!keywordFilter.trim()) return true;
    const filterLower = keywordFilter.toLowerCase();
    // Match against keywords array if present
    if (config.keywords?.some(k => k.toLowerCase().includes(filterLower))) {
      return true;
    }
    // Also match against name and probe type
    return config.name.toLowerCase().includes(filterLower) ||
           config.probe_type_name?.toLowerCase().includes(filterLower);
  });

  const sortedConfigs = filteredConfigs?.sort((a, b) => {
    const statusOrder = { critical: 0, warning: 1, unknown: 2, attention: 3, acknowledged: 4, ok: 5 };
    const order = (config: ProbeConfig) => {
      const status = isAcknowledged(config) ? 'acknowledged' : config.status;
      return status ? statusOrder[status] : 6;
    };
    return order(a) - order(b);
  });

  // Group configs by group_path or watcher
  const groupedConfigs = sortedConfigs?.reduce((acc, config) => {
    const group = groupBy === 'watcher'
      ? (config.watcher_name || 'Local')
      : (config.group_path || 'Uncategorized');
    if (!acc[group]) acc[group] = [];
    acc[group].push(config);
    return acc;
  }, {} as Record<string, ProbeConfig[]>);

  const allGroups = groupedConfigs ? Object.keys(groupedConfigs).sort() : [];
  const groups = focusedGroup && allGroups.includes(focusedGroup) ? [focusedGroup] : allGroups;

  return (
    <div className="p-6">
      <div className="mb-6 flex items-center justify-between">
        <h1 className="text-2xl font-bold text-gray-900">
          Monitor Dashboard{status?.server_name ? ` on ${status.server_name}` : ''}
        </h1>
        <div className="flex items-center gap-2">
          <button
            onClick={onFailuresClick}
            className={`flex items-center gap-2 px-3 py-2 rounded border ${
              recentFailures && recentFailures.length > 0
                ? 'border-red-200 bg-red-50 text-red-600 hover:bg-red-100'
                : 'border-green-200 bg-green-50 text-green-600 hover:bg-green-100'
            }`}
          >
            <span className={`w-2 h-2 rounded-full ${
              recentFailures && recentFailures.length > 0 ? 'bg-red-500' : 'bg-green-500'
            }`} />
            <span className="font-medium">
              {recentFailures && recentFailures.length > 0
                ? `${recentFailures.length} failure${recentFailures.length > 1 ? 's' : ''}`
                : 'No failures'}
            </span>
          </button>
          <button
            onClick={() => setShowManageModal('groups')}
            className="px-3 py-2 rounded border border-gray-200 bg-gray-50 text-gray-600 hover:bg-gray-100"
          >
            Groups
          </button>
          <button
            onClick={() => setShowManageModal('keywords')}
            className="px-3 py-2 rounded border border-gray-200 bg-gray-50 text-gray-600 hover:bg-gray-100"
          >
            Keywords
          </button>
          <button
            onClick={() => { setEditingConfig(null); setShowForm(true); }}
            className="px-4 py-2 bg-green-600 text-white rounded hover:bg-green-700"
          >
            Add Probe
          </button>
        </div>
      </div>

      <div className="space-y-4">
        <WatchersGroup />

        <div className="flex items-center gap-2 text-sm">
          <input
            type="text"
            value={keywordFilter}
            onChange={(e) => setKeywordFilter(e.target.value)}
            placeholder="Filter..."
            className="w-32 px-2 py-1 border border-gray-300 rounded focus:outline-none focus:ring-1 focus:ring-blue-500"
          />
          <div className="flex items-center">
            <select
              value={selectedKeyword}
              onChange={(e) => setSelectedKeyword(e.target.value)}
              className="px-2 py-1 border border-gray-300 rounded-l focus:outline-none focus:ring-1 focus:ring-blue-500 bg-white"
            >
              <option value="">All Keywords</option>
              {allKeywords.map(kw => (
                <option key={kw} value={kw}>{kw}</option>
              ))}
            </select>
            {selectedKeyword && (
              <button
                onClick={() => setSelectedKeyword('')}
                className="px-1.5 py-1 border border-l-0 border-gray-300 rounded-r bg-gray-50 hover:bg-gray-100 text-gray-500"
                title="Clear keyword filter"
              >
                <svg className="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M6 18L18 6M6 6l12 12" />
                </svg>
              </button>
            )}
          </div>
          <select
            value={groupBy}
            onChange={(e) => { setGroupBy(e.target.value as 'group' | 'watcher'); setFocusedGroup(null); }}
            className="px-2 py-1 border border-gray-300 rounded focus:outline-none focus:ring-1 focus:ring-blue-500 bg-white"
          >
            <option value="group">By Group</option>
            <option value="watcher">By Watcher</option>
          </select>
        </div>

        {isLoading ? (
          <div className="text-center py-12 text-gray-500">Loading probes...</div>
        ) : sortedConfigs?.length === 0 ? (
          <div className="text-center py-12 text-gray-500">
            {keywordFilter ? 'No probes match this filter.' : 'No probes configured yet.'}
          </div>
        ) : (
          <>
          {groups.map((group) => {
            const isCollapsed = collapsedGroups.has(group);
            const groupProbes = groupedConfigs![group];
            const pausedCount = groupProbes.filter(c => !c.enabled).length;
            const statusCounts = groupProbes.reduce(
              (acc, c) => {
                if (!c.enabled) return acc; // Don't count paused probes in status
                const status = isAcknowledged(c) ? 'acknowledged' : c.status || 'unknown';
                const count = status === 'attention' ? c.attention_count ?? 1 : 1;
                acc[status] = (acc[status] || 0) + count;
                return acc;
              },
              {} as Record<string, number>
            );
            return (
              <div key={group} className="bg-white rounded-lg shadow border border-gray-200 overflow-hidden">
                <div className="group flex items-center bg-gray-200 hover:bg-gray-300 transition-colors">
                  <button
                    onClick={() => toggleGroup(group)}
                    className="flex-1 px-4 py-3 flex items-center gap-3"
                  >
                    <svg
                      className={`w-5 h-5 text-gray-500 transition-transform ${isCollapsed ? '' : 'rotate-90'}`}
                      fill="none"
                      stroke="currentColor"
                      viewBox="0 0 24 24"
                    >
                      <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M9 5l7 7-7 7" />
                    </svg>
                    <h2 className="text-lg font-semibold text-gray-700">{group}</h2>
                    <div className="flex gap-2 text-xs">
                      {statusCounts.ok > 0 && (
                        <span className="text-green-600">{statusCounts.ok} ok</span>
                      )}
                      {statusCounts.attention > 0 && (
                        <span className="text-blue-600">{statusCounts.attention} attention</span>
                      )}
                      {statusCounts.warning > 0 && (
                        <span className="text-yellow-600">{statusCounts.warning} warning</span>
                      )}
                      {statusCounts.critical > 0 && (
                        <span className="text-red-600">{statusCounts.critical} critical</span>
                      )}
                      {statusCounts.unknown > 0 && (
                        <span className="text-gray-500">{statusCounts.unknown} unknown</span>
                      )}
                      {statusCounts.acknowledged > 0 && (
                        <span className="text-gray-500">{statusCounts.acknowledged} acknowledged</span>
                      )}
                      {pausedCount > 0 && (
                        <span className="text-gray-400">{pausedCount} paused</span>
                      )}
                    </div>
                  </button>
                  <button
                    onClick={() => setFocusedGroup(focusedGroup === group ? null : group)}
                    className={`px-3 py-3 transition-opacity ${focusedGroup === group ? 'opacity-100' : 'opacity-0 group-hover:opacity-100'}`}
                    title={focusedGroup === group ? 'Exit focus mode' : 'Focus on this group'}
                  >
                    <svg className={`w-5 h-5 ${focusedGroup === group ? 'text-blue-600' : 'text-gray-500 hover:text-gray-700'}`} fill="none" stroke="currentColor" viewBox="0 0 24 24">
                      <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M15 12a3 3 0 11-6 0 3 3 0 016 0z" />
                      <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M2.458 12C3.732 7.943 7.523 5 12 5c4.478 0 8.268 2.943 9.542 7-1.274 4.057-5.064 7-9.542 7-4.477 0-8.268-2.943-9.542-7z" />
                      {focusedGroup === group && (
                        <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M4 20L20 4" />
                      )}
                    </svg>
                  </button>
                </div>
                {!isCollapsed && (
                  <div className="divide-y divide-gray-300">
                    {groupedConfigs![group].map((config) => (
                      <ProbeRow
                        key={config.id}
                        config={config}
                        keywordColors={keywordColors}
                        secondaryLabel={groupBy === 'watcher'
                          ? (config.group_path ? { text: config.group_path } : undefined)
                          : (config.watcher_name ? { text: config.watcher_name, color: watcherStatusColors[config.watcher_name] } : undefined)
                        }
                        isRunning={runningProbes.has(config.id)}
                        onClick={() => onProbeClick(config)}
                        onEdit={() => { setEditingConfig(config); setShowForm(true); }}
                        onRerun={() => rerunMutation.mutate(config.id)}
                        onPauseToggle={() => pauseToggleMutation.mutate({
                          id: config.id,
                          enabled: !config.enabled,
                        })}
                        onDelete={() => {
                          if (confirm(`Delete probe "${config.name}"?`)) {
                            deleteMutation.mutate(config.id);
                          }
                        }}
                        onKeywordClick={setSelectedKeyword}
                        onAcknowledge={(status) => acknowledgeMutation.mutate({ id: config.id, status })}
                        onUnacknowledge={() => unacknowledgeMutation.mutate(config.id)}
                        onAcknowledgeIncident={(id) => acknowledgeIncidentMutation.mutate(id)}
                      />
                    ))}
                  </div>
                )}
              </div>
            );
          })}
          </>
        )}
      </div>

      {showForm && watchers && (
        <ProbeConfigForm
          watchers={watchers}
          editingConfig={editingConfig}
          keywordColors={keywordColors}
          onClose={() => { setShowForm(false); setEditingConfig(null); }}
          onSaved={() => {
            setShowForm(false);
            setEditingConfig(null);
            queryClient.invalidateQueries({ queryKey: ['probeConfigs'] });
            queryClient.invalidateQueries({ queryKey: ['keywordColors'] });
          }}
          onRerun={trackRunningProbe}
        />
      )}

      {showManageModal && (
        <ManageModal
          type={showManageModal}
          configs={configs || []}
          keywordColors={keywordColors}
          onRename={(oldName, newName) => {
            if (showManageModal === 'groups') {
              renameGroupMutation.mutate({ oldName, newName });
            } else {
              renameKeywordMutation.mutate({ oldName, newName });
            }
          }}
          onSetColor={(keyword, colorIndex) => {
            setKeywordColorMutation.mutate({ keyword, colorIndex });
          }}
          onClose={() => setShowManageModal(null)}
        />
      )}
    </div>
  );
}

interface ManageModalProps {
  type: 'groups' | 'keywords';
  configs: ProbeConfig[];
  keywordColors: Record<string, number>;
  onRename: (oldName: string, newName: string) => void;
  onSetColor?: (keyword: string, colorIndex: number) => void;
  onClose: () => void;
}

function ManageModal({ type, configs, keywordColors, onRename, onSetColor, onClose }: ManageModalProps) {
  const [editingItem, setEditingItem] = useState<string | null>(null);
  const [editValue, setEditValue] = useState('');

  // Extract items with counts
  const items = useMemo(() => {
    const counts = new Map<string, number>();
    configs.forEach(config => {
      if (type === 'groups') {
        const group = config.group_path || '';
        if (group) {
          counts.set(group, (counts.get(group) || 0) + 1);
        }
      } else {
        config.keywords?.forEach(keyword => {
          counts.set(keyword, (counts.get(keyword) || 0) + 1);
        });
      }
    });
    return Array.from(counts.entries())
      .sort((a, b) => a[0].localeCompare(b[0]))
      .map(([name, count]) => ({ name, count }));
  }, [configs, type]);

  const handleSave = () => {
    if (editingItem && editValue !== editingItem) {
      onRename(editingItem, editValue);
    }
    setEditingItem(null);
  };

  const handleDelete = (name: string) => {
    if (confirm(`Remove "${name}" from all probes?`)) {
      onRename(name, '');
    }
  };

  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        if (editingItem) {
          setEditingItem(null);
        } else {
          onClose();
        }
      }
    };
    document.addEventListener('keydown', handleKeyDown);
    return () => document.removeEventListener('keydown', handleKeyDown);
  }, [editingItem, onClose]);

  return (
    <div className="fixed inset-0 bg-black/50 flex items-center justify-center p-4 z-50">
      <div className="bg-white rounded-lg shadow-xl w-full max-w-md max-h-[80vh] overflow-hidden flex flex-col">
        <div className="p-4 border-b flex items-center justify-between">
          <h3 className="text-lg font-semibold">
            Manage {type === 'groups' ? 'Groups' : 'Keywords'}
          </h3>
          <button onClick={onClose} className="text-gray-400 hover:text-gray-600">
            <svg className="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M6 18L18 6M6 6l12 12" />
            </svg>
          </button>
        </div>
        <div className="flex-1 overflow-y-auto p-4">
          {items.length === 0 ? (
            <p className="text-gray-500 text-center py-8">
              No {type} defined yet.
            </p>
          ) : (
            <div className="space-y-2">
              {items.map(({ name, count }) => {
                const colorIndex = keywordColors[name] ?? 0;
                const color = getColorByIndex(colorIndex);
                return (
                  <div key={name} className="flex items-center gap-2 p-2 rounded hover:bg-gray-50">
                    {type === 'keywords' && (
                      <button
                        onClick={() => onSetColor?.(name, (colorIndex + 1) % COLOR_PALETTE.length)}
                        className="w-6 h-6 rounded-full border-2 border-white shadow-sm flex-shrink-0"
                        style={{ backgroundColor: color.hex }}
                        title="Click to change color"
                      />
                    )}
                    {editingItem === name ? (
                      <input
                        type="text"
                        value={editValue}
                        onChange={(e) => setEditValue(e.target.value)}
                        onBlur={handleSave}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter') handleSave();
                          if (e.key === 'Escape') setEditingItem(null);
                        }}
                        className="flex-1 px-2 py-1 border rounded"
                        autoFocus
                      />
                    ) : (
                      <span
                        className="flex-1 cursor-pointer hover:text-blue-600"
                        onClick={() => {
                          setEditingItem(name);
                          setEditValue(name);
                        }}
                      >
                        {name}
                      </span>
                    )}
                    <span className="text-xs text-gray-400">{count} probe{count !== 1 ? 's' : ''}</span>
                    <button
                      onClick={() => handleDelete(name)}
                      className="text-gray-400 hover:text-red-600 p-1"
                      title="Remove from all probes"
                    >
                      <svg className="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                        <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16" />
                      </svg>
                    </button>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
