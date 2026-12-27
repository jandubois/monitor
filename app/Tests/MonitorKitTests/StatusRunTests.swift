import Foundation
import Testing

@testable import MonitorKit

@Suite struct StatusRunTests {
  let start = Date(timeIntervalSince1970: 1_000_000)

  /// Results one minute apart. The newest is first, as in the server's answer.
  func results(_ statuses: [ProbeStatus]) -> [ProbeResult] {
    statuses.enumerated().map { index, status in
      ProbeResult(status: status, executedAt: start - Double(index) * 60)
    }
  }

  @Test func groupsConsecutiveResults() {
    let runs = StatusRun.latest(in: results([.critical, .ok, .ok, .critical]), now: start)
    #expect(
      runs == [
        StatusRun(status: .critical, since: start, isStartKnown: true),
        StatusRun(status: .ok, since: start - 120, isStartKnown: true),
        StatusRun(status: .critical, since: start - 180, isStartKnown: true),
      ])
  }

  @Test func keepsTheFiveNewestRuns() {
    let runs = StatusRun.latest(
      in: results([.ok, .warning, .ok, .warning, .ok, .critical]), now: start)
    #expect(runs.map(\.status) == [.ok, .warning, .ok, .warning, .ok])
  }

  @Test func doesNotKnowTheStartOfARunThatReachesTheLimit() {
    let full = StatusRun.latest(
      in: results([.critical] + Array(repeating: .ok, count: 99)), now: start)
    #expect(full.map(\.isStartKnown) == [true, false])
    let shorter = StatusRun.latest(
      in: results(Array(repeating: .ok, count: 99)), now: start)
    #expect(shorter.map(\.isStartKnown) == [true])
  }

  @Test(arguments: [(28.0, true), (29.5, false)])
  func doesNotKnowTheStartOfARunWhoseOlderResultsMayBeDeleted(days: Double, isKnown: Bool) {
    let old = ProbeResult(status: .ok, executedAt: start - days * 86400)
    #expect(StatusRun.latest(in: [old], now: start).map(\.isStartKnown) == [isKnown])
  }

  @Test func hasNoRunsWithoutResults() {
    #expect(StatusRun.latest(in: [], now: start).isEmpty)
  }
}
