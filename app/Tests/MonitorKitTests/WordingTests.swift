import Foundation
import Testing

@testable import MonitorKit

@Suite struct WordingTests {
  let now = Date(timeIntervalSince1970: 1_798_356_609)  // 2026-12-27 07:30:09 UTC

  @Test(arguments: [
    (-5.0, "<1m"), (59, "<1m"), (60, "1m"), (3599, "59m"), (3600, "1h"), (86399, "23h"),
    (86400, "1d"), (300_000, "3d"),
  ])
  func formatsAge(seconds: Double, text: String) {
    #expect(shortAge(of: now - seconds, now: now) == text)
  }

  @Test func addsTheDateToATimeBeforeToday() {
    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = .gmt
    let locale = Locale(identifier: "en_GB")
    func text(_ secondsAgo: Double) -> String {
      updateTime(now - secondsAgo, now: now, calendar: calendar, locale: locale)
    }
    #expect(text(60) == "07:29")
    // What joins the two parts depends on the macOS version.
    #expect(text(8 * 3600).hasPrefix("26 Dec"))
    #expect(text(8 * 3600).hasSuffix("23:30"))
  }

  @Test func describesTheMenuBarItemInWords() {
    func label(_ state: MonitorStore.State) -> String {
      state.accessibilityLabel { _ in "07:29" }
    }
    let alarm = probe(1, status: .critical, alarm: true)
    let waiting = probe(2, status: .attention, attentionCount: 10)
    #expect(label(.current([alarm, alarm, waiting], now)) == "Monitor: 2 alarms, 10 waiting")
    #expect(label(.current([alarm], now)) == "Monitor: 1 alarm")
    #expect(label(.current([], now)) == "Monitor: no alarms")
    #expect(
      label(.unreachable(.tokenRejected, lastUpdate: now))
        == "Monitor: no current data, last update 07:29")
    #expect(
      label(.unreachable(.tokenRejected, lastUpdate: nil))
        == "Monitor: no current data, no update yet")
    #expect(label(.connecting) == "Monitor: connecting")
    #expect(label(.notConfigured(.missingURL)) == "Monitor: not set up")
  }

  @Test func describesTheCountsInWords() {
    #expect(ProbeCount.allCases.map { $0.text(3) } == ["3 alarms", "3 waiting", "3 ok", "3 muted"])
    #expect(ProbeCount.alarms.text(1) == "1 alarm")
    #expect(ProbeCount.alarms.text(0) == "0 alarms")
    #expect(ProbeCount.muted.text(nil) == "Muted: no current data")
  }

  @Test func describesTheTimesOfTheRuns() {
    let last = now - 240
    let next = now + 3400
    func times(_ probe: Probe) -> String { probe.runTimes(now: now) }
    #expect(times(probe(1, lastRun: last, nextRun: next)) == "4m ago, next in 56m")
    #expect(times(probe(1, lastRun: last, nextRun: now - 1)) == "4m ago, due now")
    #expect(times(probe(1, overdue: true, lastRun: last, nextRun: last)) == "4m ago, overdue")
    #expect(times(probe(1, enabled: false, lastRun: last, nextRun: next)) == "4m ago")
    #expect(times(probe(1, status: nil)) == "")
    #expect(times(probe(1, lastRun: last)) == "4m ago")
  }

  func state(_ probe: Probe, _ run: StatusRun? = nil) -> String {
    probe.stateTitle + probe.stateSuffix(latestRun: run, now: now) { _ in "07:29" }
  }

  @Test func describesAProbesState() {
    let critical = StatusRun(status: .critical, since: now - 60, isStartKnown: true)
    let warning = StatusRun(status: .warning, since: now - 300_000, isStartKnown: false)
    let alarm = probe(1, status: .critical, alarm: true)
    #expect(state(alarm) == "Critical")
    #expect(state(alarm, critical) == "Critical since 07:29")
    // The history is older than the status.
    #expect(state(alarm, warning) == "Critical")
    #expect(
      state(probe(1, status: .warning, acknowledged: true), warning)
        == "Warning for over 3d, acknowledged")
    let overdue = probe(1, status: .critical, overdue: true, alarm: true)
    #expect(state(overdue, critical) == "Critical since 07:29, overdue")
    #expect(state(overdue) == "Critical, overdue")
    #expect(state(probe(1, enabled: false, status: .critical), critical) == "Paused")
    #expect(state(probe(1, status: nil)) == "No results yet")
    #expect(state(probe(1)) == "OK")
  }

  @Test func saysHowManyIncidentsToAcknowledge() {
    let run = StatusRun(status: .critical, since: now - 60, isStartKnown: true)
    func text(_ condition: ProbeStatus, overdue: Bool? = nil, count: Int = 2) -> String {
      let incidents = (0..<count).map { incident($0) }
      return state(
        probe(
          1, status: .critical, condition: condition, overdue: overdue, alarm: true,
          incidents: incidents), run)
    }
    #expect(text(.ok) == "Critical until you acknowledge 2 incidents")
    #expect(text(.ok, count: 1) == "Critical until you acknowledge 1 incident")
    #expect(text(.warning, overdue: true) == "Critical until you acknowledge 2 incidents, overdue")
    // The probe stays critical without the incidents.
    #expect(text(.critical) == "Critical since 07:29")
  }

  @Test func namesTheNumberOfRuns() {
    #expect(probe(1, lastRun: now).runsTitle(count: 48) == "Last 48 runs")
    #expect(probe(1, lastRun: now).runsTitle(count: 1) == "Last run")
    #expect(probe(1, lastRun: now).runsTitle(count: 0) == "Last run")
    #expect(probe(1).runsTitle(count: 0) == "No runs yet")
  }

  @Test(arguments: [
    (60.0, "last minute"), (7140.0, "last 119 minutes"), (7200.0, "last 2 hours"),
    (169_200.0, "last 47 hours"), (172_800.0, "last 2 days"), (356_400.0, "last 4 days"),
  ])
  func namesTheTimeSpanOfATrend(seconds: Double, text: String) throws {
    #expect(
      try disk(hoursAgo: [0, seconds / 3600], now: now).trendTitle(now: now)
        == "Free space, \(text)")
  }

  @Test func describesATrend() throws {
    let text = "In the last 4 days, free space went from 104 GB to 8.2 GB"
    #expect(try disk(hoursAgo: [0, 99], now: now).trendLabel(now: now) == text)
    #expect(
      try disk(hoursAgo: [0, 99], now: now, minimum: 20).trendLabel(now: now)
        == "\(text), and the minimum is 20 GB")
  }

  private func disk(hoursAgo: [Double], now: Date, minimum: Double? = nil) throws -> DiskSpace {
    let results = zip([8.2, 104], hoursAgo).map { free, hours in
      diskResult(free: free, size: 494, at: now - hours * 3600)
    }
    return try #require(
      DiskSpace(results: results, arguments: minimum.map { Numbers(["Min Free GB": $0]) }))
  }

  @Test func describesARunOfResults() {
    let known = StatusRun(status: .critical, since: now - 1920, isStartKnown: true)
    #expect(known.startText(now: now) == "started 32m ago")
    let older = StatusRun(status: .ok, since: now - 300_000, isStartKnown: false)
    #expect(older.startText(now: now) == "started over 3d ago")
  }
}
