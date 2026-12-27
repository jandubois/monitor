import Foundation

/// A macOS notification about a probe.
public struct ProbeNotification: Equatable, Sendable {
  /// A new notification replaces an older one with the same id in Notification Center.
  public let id: String
  public let probeID: Int
  public let title: String
  public let subtitle: String
  public let body: String
  public let hasSound: Bool
}

/// What the app last saw of each probe on one server.
public struct NotificationMemory: Codable, Equatable, Sendable {
  private struct Seen: Codable, Equatable {
    var status = ProbeStatus.ok
    /// The highest incident id. The server never reuses an id or gives a new incident a lower one.
    var incidentID = 0
  }

  private var server: URL?
  private var seen: [Int: Seen] = [:]

  public init() {}

  /// Remembers the probes, and returns the notifications for what has changed.
  public mutating func update(
    with probes: [Probe], from server: URL, at now: Date
  ) -> [ProbeNotification] {
    // The menu bar already shows what the first answer from a server contains.
    let isFirstAnswer = server != self.server
    let old = isFirstAnswer ? [:] : seen
    self.server = server
    seen = [:]
    var notifications: [ProbeNotification] = []
    for probe in probes {
      let last = old[probe.id]
      if probe.inactiveReason != nil && !isFirstAnswer {
        seen[probe.id] = last
        continue
      }
      let before = last ?? Seen()
      let incidents = (probe.incidents ?? []).sorted { $0.id < $1.id }
      // The server omits the condition if the probe doesn't have results yet and isn't overdue.
      let after = Seen(
        status: probe.conditionStatus ?? before.status,
        incidentID: max(before.incidentID, incidents.last?.id ?? 0))
      seen[probe.id] = after
      if isFirstAnswer { continue }

      if after.status.severity > before.status.severity {
        if probe.acknowledged != true {
          notifications.append(.alarm(probe, status: after.status, now: now))
        }
      } else if after.status.severity == 0 && before.status.severity > 0 {
        notifications.append(.recovery(probe, from: before.status, to: after.status))
      }
      for incident in incidents where incident.id > before.incidentID {
        notifications.append(.incident(incident, of: probe))
      }
    }
    return notifications
  }
}

extension ProbeStatus {
  fileprivate var severity: Int {
    switch self {
    case .ok, .attention: 0
    case .unknown: 1
    case .warning: 2
    case .critical: 3
    }
  }
}

extension ProbeNotification {
  fileprivate static func alarm(_ probe: Probe, status: ProbeStatus, now: Date) -> Self {
    var subtitle = status.rawValue
    var body = probe.summary ?? ""
    // The last result can be ok, so it doesn't explain the alarm.
    if probe.overdue == true {
      subtitle += ", overdue"
      body =
        probe.lastExecutedAt.map { "The last result is \(shortAge(of: $0, now: now)) old." }
        ?? "No results yet"
    }
    return condition(probe, subtitle: subtitle, body: body, hasSound: true)
  }

  fileprivate static func recovery(
    _ probe: Probe, from old: ProbeStatus, to new: ProbeStatus
  ) -> Self {
    condition(
      probe, subtitle: "\(new.rawValue), was \(old.rawValue)", body: probe.summary ?? "",
      hasSound: false)
  }

  fileprivate static func incident(_ incident: Incident, of probe: Probe) -> Self {
    Self(
      id: "incident-\(incident.id)", probeID: probe.id, title: probe.nameWithWatcher,
      subtitle: "Incident", body: incident.summary, hasSound: true)
  }

  /// Alarms and recoveries share an id, so that a recovery replaces the alarm.
  private static func condition(
    _ probe: Probe, subtitle: String, body: String, hasSound: Bool
  ) -> Self {
    Self(
      id: "probe-\(probe.id)", probeID: probe.id, title: probe.nameWithWatcher,
      subtitle: subtitle, body: body, hasSound: hasSound)
  }
}
