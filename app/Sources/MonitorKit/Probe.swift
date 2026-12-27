import Foundation

public enum ProbeStatus: String, Decodable, Sendable {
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
}

/// A probe as `GET /api/probe-configs` returns it. See "User API" in docs/architecture.md.
public struct Probe: Decodable, Equatable, Identifiable, Sendable {
  public let id: Int
  public let name: String
  public let watcherName: String?
  public let enabled: Bool
  public let status: ProbeStatus?
  public let acknowledged: Bool?
  public let alarm: Bool?
  public let incidents: [Incident]?
  public let attentionCount: Int?
  public let lastSummary: String?
  public let lastMessage: String?
  public let lastExecutedAt: Date?

  public static func decodeList(_ data: Data) throws -> [Probe] {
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
    return try decoder.decode([Probe].self, from: data)
  }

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
}
