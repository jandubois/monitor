-- Only warnings wait for the user's acknowledgement. Other events are history.
-- acknowledged_at stays NULL, because no user acknowledged them.
UPDATE watcher_events SET acknowledged = 1 WHERE acknowledged = 0 AND severity != 'warning';
