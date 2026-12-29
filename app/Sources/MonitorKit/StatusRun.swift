import Foundation

/// Consecutive results with the same status.
public struct StatusRun: Decodable, Equatable, Sendable {
  public let status: ProbeStatus
  /// When the oldest of these results ran.
  public let since: Date
  /// False if the server may have deleted older results with the same status.
  public let isStartKnown: Bool

  private enum CodingKeys: String, CodingKey {
    case status, since
    case isStartKnown = "startKnown"
  }
}
