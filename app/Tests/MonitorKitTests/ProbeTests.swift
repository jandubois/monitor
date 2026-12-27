import Foundation
import Testing

@testable import MonitorKit

@Suite struct ProbeTests {
  @Test func decodesTheServersAnswer() throws {
    let probes = try Probe.decodeList(fixtureData())
    #expect(probes.count == 14)
    let bot = try #require(probes.first { $0.name == "Release bot" })
    #expect(bot.watcherName == "nas")
    #expect(bot.status == .critical)
    #expect(bot.alarm == true)
    #expect(bot.incidents?.map(\.id) == [2, 1])
    #expect(bot.lastSummary == "18 merged, 5 re-runs")
    #expect(bot.lastExecutedAt == Date(timeIntervalSince1970: 1_798_356_609))
    #expect(probes.first { $0.name == "GitHub inbox" }?.attentionCount == 10)
  }

  @Test func decodesAnUnfamiliarStatusAsUnknown() throws {
    #expect(try decodeProbe(#""status": "exploded""#).status == .unknown)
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
}
