/// These rules must agree with web/frontend/src/utils/alarms.ts and
/// web/frontend/src/components/ProbeRow.tsx.
extension Probe {
  /// Whether the probe's condition is an alarm that the user hasn't acknowledged yet. `alarm`
  /// alone can't tell, because an open incident sets it too.
  public var canAcknowledge: Bool {
    guard alarm == true, acknowledged != true else { return false }
    return switch conditionStatus {
    case .critical, .warning, .unknown: true
    case .ok, .attention, nil: false
    }
  }

  /// Whether the user has acknowledged the condition, even if an incident is still open.
  public var canUndoAcknowledgement: Bool { enabled && acknowledged == true }

  /// Whether to show the probe as acknowledged. The user acknowledges each incident
  /// separately, so a probe with an open one doesn't count as acknowledged.
  public var isAcknowledged: Bool { canUndoAcknowledgement && (incidents ?? []).isEmpty }
}
