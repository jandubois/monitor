import Foundation

/// Consecutive results with the same status.
public struct StatusRun: Equatable, Sendable {
  public let status: ProbeStatus
  /// When the oldest of these results ran.
  public let since: Date
  /// False if the server may have older results with the same status.
  public let isStartKnown: Bool

  /// Returns the five newest runs, newest first. The results must be in that order too.
  public static func latest(in results: [ProbeResult], now: Date) -> [StatusRun] {
    // The server deletes results after 30 days. For a daily probe, the oldest result that is
    // left can be a day younger than that.
    let mayHaveOlderResults = now - 29 * 86400
    var runs: [StatusRun] = []
    for (index, result) in results.enumerated() {
      if runs.last?.status == result.status {
        runs.removeLast()
      } else if runs.count == 5 {
        break
      }
      runs.append(
        StatusRun(
          status: result.status, since: result.executedAt,
          isStartKnown: index + 1 < ProbeResult.limit
            && result.executedAt > mayHaveOlderResults))
    }
    return runs
  }
}
