import Foundation

public enum InactiveReason: Sendable {
  case paused, noResults

  public var label: String {
    switch self {
    case .paused: "paused"
    case .noResults: "no results yet"
    }
  }
}

/// The probes, grouped and sorted for display. Every probe is in exactly one group.
public struct ProbeList: Sendable {
  public struct Inactive: Identifiable, Sendable {
    public let probe: Probe
    public let reason: InactiveReason
    public var id: Int { probe.id }
  }

  public private(set) var alarms: [Probe] = []
  public private(set) var attention: [Probe] = []
  public private(set) var acknowledged: [Probe] = []
  public private(set) var pinned: [Probe] = []
  public private(set) var ok: [Probe] = []
  public private(set) var inactive: [Inactive] = []

  public init(_ probes: [Probe], pinned pinnedIDs: Set<Int> = []) {
    let byName = probes.sorted {
      let order = $0.name.localizedStandardCompare($1.name)
      return order == .orderedSame ? $0.id < $1.id : order == .orderedAscending
    }
    for probe in byName {
      if probe.alarm == true {
        alarms.append(probe)
      } else if !probe.enabled {
        inactive.append(Inactive(probe: probe, reason: .paused))
      } else if probe.isAcknowledged {
        acknowledged.append(probe)
      } else if probe.status == .attention {
        attention.append(probe)
      } else if probe.status == .ok {
        if pinnedIDs.contains(probe.id) { pinned.append(probe) } else { ok.append(probe) }
      } else if probe.status == nil {
        inactive.append(Inactive(probe: probe, reason: .noResults))
      } else {
        // The API doesn't say whether the watcher is paused. But for an enabled probe with a
        // critical, warning or unknown status, the server omits `alarm` only if the watcher is
        // paused or the user has acknowledged the status. Acknowledged probes are handled above.
        inactive.append(Inactive(probe: probe, reason: .paused))
      }
    }
    // The sort is stable, so probes with the same severity stay in name order.
    alarms.sort { $0.severity < $1.severity }
    acknowledged.sort { $0.severity < $1.severity }
  }

  public var alarmCount: Int { alarms.count }

  /// The number of items that wait for the user, which can be more than one per probe.
  public var attentionCount: Int { attention.reduce(0) { $0 + ($1.attentionCount ?? 1) } }

  public var worstAlarm: ProbeStatus? { alarms.first?.status }

  /// Describes the `ok` and `inactive` groups, such as "5 more ok, 3 paused".
  public var moreLabel: String? {
    let paused = inactive.count { $0.reason == .paused }
    let parts = [
      (ok.count, "more ok"), (paused, "paused"), (inactive.count - paused, "without results"),
    ]
    let text = parts.filter { $0.0 > 0 }.map { "\($0) \($1)" }.joined(separator: ", ")
    return text.isEmpty ? nil : text
  }
}

extension Probe {
  /// Must agree with `isAcknowledged` in web/frontend/src/utils/alarms.ts.
  fileprivate var isAcknowledged: Bool {
    enabled && acknowledged == true && (incidents ?? []).isEmpty
  }

  fileprivate var severity: Int {
    switch status {
    case .critical: 0
    case .warning: 1
    case .unknown: 2
    default: 3
    }
  }
}
