import type { ProbeConfig } from '../api/types';

// Whether the probe's condition is an alarm that the user hasn't acknowledged yet.
// The alarm field alone can't tell, because an open incident sets it too.
export function canAcknowledge(config: ProbeConfig): boolean {
  const isAlarm = ['critical', 'warning', 'unknown'].includes(config.condition_status ?? '');
  return !!config.alarm && isAlarm && !config.acknowledged;
}

// Whether to show the probe as acknowledged. The user acknowledges each incident
// separately, so a probe with an open one doesn't count as acknowledged.
export function isAcknowledged(config: ProbeConfig): boolean {
  return config.enabled && !!config.acknowledged && !config.incidents?.length;
}
