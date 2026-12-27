import Foundation
import Testing

@testable import MonitorKit

@Suite struct ProbeTests {
  @Test func decodesTheServersAnswer() throws {
    let probes = try fixtureProbes()
    #expect(probes.count == 14)
    let bot = try #require(probes.first { $0.name == "Release bot" })
    #expect(bot.watcherName == "nas")
    #expect(bot.status == .critical)
    #expect(bot.alarm == true)
    #expect(bot.conditionStatus == .ok)
    #expect(bot.timeoutSeconds == 30)
    #expect(bot.nextRunAt == Date(timeIntervalSince1970: 1_798_360_209))
    #expect(
      bot.incidents == [
        incident(2, "Failed write (#112)"),
        incident(1, "Merged a held PR (#101)", url: "https://example.com/101"),
      ])
    #expect(bot.lastSummary == "18 merged, 5 re-runs")
    #expect(bot.lastExecutedAt == Date(timeIntervalSince1970: 1_798_356_609))
    #expect(bot.recentStatuses == [.ok, .ok, .warning])
    #expect(
      probes.first { $0.name == "Disk: / on laptop" }?.arguments == Numbers(["Min Free GB": 100]))
    #expect(probes.first { $0.name == "Never ran" }?.recentStatuses == nil)
    #expect(probes.first { $0.name == "GitHub inbox" }?.attentionCount == 10)
    #expect(probes.first { $0.name == "Disk: / on parked" }?.overdue == true)
  }

  @Test func decodesAnUnfamiliarStatusAsUnknown() throws {
    #expect(try decodeProbe(#""status": "exploded""#).status == .unknown)
    let recent = try decodeProbe(#""recent_statuses": ["ok", "exploded"]"#).recentStatuses
    #expect(recent == [.ok, .unknown])
  }

  @Test(arguments: [
    ("2026-12-27T07:30:09Z", 1_798_356_609.0),
    ("2026-12-27T07:30:09.5Z", 1_798_356_609.5),
    ("2026-12-27T07:30:09.500000000Z", 1_798_356_609.5),
    ("2026-12-27T00:30:09-07:00", 1_798_356_609.0),
  ])
  func decodesDate(text: String, seconds: Double) throws {
    let date = try #require(try decodeProbe(#""last_executed_at": "\#(text)""#).lastExecutedAt)
    #expect(abs(date.timeIntervalSince1970 - seconds) < 0.001)
  }

  @Test func namesTheWatcherUnlessTheNameAlreadyDoes() {
    #expect(probe(1, "Backup", watcher: "nas").nameWithWatcher == "Backup on nas")
    #expect(probe(1, "Disk: / on nas", watcher: "nas").nameWithWatcher == "Disk: / on nas")
    #expect(probe(1, "Backup").nameWithWatcher == "Backup")
  }

  @Test func summaryFallsBackToTheMessagesFirstLine() {
    #expect(probe(1, summary: "Short", message: "Long").summary == "Short")
    #expect(probe(1, summary: "", message: "First\n\nSecond").summary == "First")
    #expect(probe(1).summary == nil)
  }

  @Test func theStripEndsWithTheNewestStatus() {
    let recent = [ProbeStatus.critical, .ok, .warning]
    #expect(probe(1, recent: recent).statusStrip == [.warning, .ok, .critical])
    #expect(probe(1).statusStrip.isEmpty)
  }

  @Test func theFirstIncidentIsTheReason() {
    let incidents = [incident(1, "One"), incident(2, "Two")]
    #expect(probe(1, incidents: incidents, summary: "Fine").reason == "One")
    #expect(probe(1, incidents: [], summary: "Fine").reason == "Fine")
    #expect(probe(1).reason == nil)
  }

  @Test func theReasonSaysThatAProbeIsOverdue() {
    #expect(probe(1, overdue: true, summary: "Fine").reason == "Overdue, last result: Fine")
    #expect(probe(1, overdue: true).reason == "Overdue")
    let incidents = [incident(1, "One")]
    #expect(probe(1, overdue: true, incidents: incidents).reason == "One")
  }

  @Test(arguments: [ProbeStatus.critical, .warning, .unknown])
  func offersToAcknowledgeAnAlarm(status: ProbeStatus) {
    let alarm = probe(1, status: status, alarm: true)
    #expect(alarm.canAcknowledge)
    #expect(!alarm.canUndoAcknowledgement)
  }

  @Test func offersToAcknowledgeOnlyTheCondition() {
    let incidents = [incident(1)]
    // Only the incident causes the alarm.
    let ok = probe(1, status: .critical, condition: .ok, alarm: true, incidents: incidents)
    #expect(!ok.canAcknowledge)
    let done = probe(
      1, status: .critical, condition: .warning, acknowledged: true, alarm: true,
      incidents: incidents)
    #expect(!done.canAcknowledge)
    #expect(done.canUndoAcknowledgement)
    #expect(!done.isAcknowledged)
  }

  @Test func aProbeWithoutAnAlarmHasNothingToAcknowledge() {
    // The server omits `alarm` because the watcher is paused.
    #expect(!probe(1, status: .critical).canAcknowledge)
    #expect(!probe(1, status: nil).canAcknowledge)
    let disabled = probe(1, enabled: false, status: .critical, acknowledged: true)
    #expect(!disabled.canUndoAcknowledgement)
  }

  @Test func theTooltipStartsWithTheIncidents() {
    let incidents = [incident(1, "One"), incident(2, "Two")]
    #expect(probe(1, incidents: incidents, summary: "Fine").tooltip == "One\nTwo\nFine")
    #expect(probe(1, summary: "Fine").tooltip == "Fine")
    #expect(probe(1).tooltip == "")
  }
}
