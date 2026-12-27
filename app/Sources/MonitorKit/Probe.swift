import Foundation

public enum ProbeStatus: String, Codable, Sendable {
  case ok, attention, warning, critical, unknown

  /// Decodes a status as `unknown` if this version of the app doesn't know it. Otherwise, one
  /// such probe would hide all the others.
  public init(from decoder: any Decoder) throws {
    let text = try decoder.singleValueContainer().decode(String.self)
    self = ProbeStatus(rawValue: text) ?? .unknown
  }
}

public struct Incident: Decodable, Equatable, Sendable {
  public let id: Int
  public let summary: String
  public let url: String?
}

/// A result as `GET /api/results/{config_id}` returns it.
public struct ProbeResult: Decodable, Equatable, Sendable {
  public let status: ProbeStatus
  public let executedAt: Date
  let metrics: Numbers?

  /// The server returns at most this many results.
  static let limit = 100
}

/// A probe as `GET /api/probe-configs` returns it. See "User API" in docs/architecture.md.
public struct Probe: Decodable, Equatable, Identifiable, Sendable {
  public let id: Int
  public let name: String
  public let watcherName: String?
  public let enabled: Bool
  public let timeoutSeconds: Int
  public let status: ProbeStatus?
  /// What `status` would be without the open incidents.
  public let conditionStatus: ProbeStatus?
  public let overdue: Bool?
  public let acknowledged: Bool?
  public let alarm: Bool?
  public let incidents: [Incident]?
  public let attentionCount: Int?
  /// The statuses of the last results, newest first. Nil if the probe doesn't have results yet, or
  /// if the server is too old to send them.
  public let recentStatuses: [ProbeStatus]?
  public let lastSummary: String?
  public let lastMessage: String?
  public let lastExecutedAt: Date?
  public let nextRunAt: Date?
  public let arguments: Numbers?

  /// The name followed by " on <watcher>", unless the name already contains the watcher's name.
  public var nameWithWatcher: String {
    guard let watcherName, !watcherName.isEmpty,
      !name.localizedCaseInsensitiveContains(watcherName)
    else { return name }
    return "\(name) on \(watcherName)"
  }

  /// The last result's summary, or else the first line of its message.
  public var summary: String? {
    if let lastSummary, !lastSummary.isEmpty { return lastSummary }
    return lastMessage?.split(whereSeparator: \.isNewline).first.map(String.init)
  }

  /// Why the probe has its status: the first open incident, or else the summary. The summary of
  /// an overdue probe is old and can sound fine, so the reason then starts with "Overdue".
  public var reason: String? {
    if let incident = incidents?.first { return incident.summary }
    guard overdue == true else { return summary }
    return summary.map { "Overdue, last result: \($0)" } ?? "Overdue"
  }

  /// The recent statuses in the order for display, oldest first.
  public var statusStrip: [ProbeStatus] { (recentStatuses ?? []).reversed() }

  /// The open incidents and the summary, one per line. The incidents come first because they
  /// can be the reason for an alarm that the summary doesn't explain.
  public var tooltip: String {
    ((incidents ?? []).map(\.summary) + [summary].compactMap(\.self)).joined(separator: "\n")
  }
}

func decodeAnswer<Answer: Decodable>(_ data: Data) throws -> Answer {
  let decoder = JSONDecoder()
  decoder.keyDecodingStrategy = .convertFromSnakeCase
  decoder.dateDecodingStrategy = .custom { decoder in
    let container = try decoder.singleValueContainer()
    let text = try container.decode(String.self)
    // Each format rejects the other's dates.
    for fractionalSeconds in [false, true] {
      let format = Date.ISO8601FormatStyle(includingFractionalSeconds: fractionalSeconds)
      if let date = try? format.parse(text) { return date }
    }
    throw DecodingError.dataCorruptedError(
      in: container, debugDescription: "\(text) isn't an RFC 3339 date")
  }
  return try decoder.decode(Answer.self, from: data)
}
