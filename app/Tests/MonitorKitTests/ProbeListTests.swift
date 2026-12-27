import Testing

@testable import MonitorKit

@Suite struct ProbeListTests {
  @Test func groupsEveryProbeInTheServersAnswer() throws {
    let list = ProbeList(try fixtureProbes(), pinned: [9, 1])
    #expect(
      list.alarms.map(\.name) == ["Disk: / on laptop", "Release bot", "Git Lint: work", "Backup"])
    #expect(list.attention.map(\.name) == ["GitHub inbox"])
    #expect(list.acknowledged.map(\.name) == ["Git Lint: personal"])
    #expect(list.pinned.map(\.name) == ["Nightly build"])
    #expect(
      list.ok.map(\.name) == [
        "Certificates", "Disk: / on desktop", "Disk: /volume1", "Weekly report",
      ])
    #expect(list.inactive.map(\.probe.name) == ["Disk: / on parked", "Never ran", "Old check"])
    #expect(list.inactive.map(\.reason) == [.paused, .noResults, .paused])
    #expect(list.alarmCount == 4)
    #expect(list.attentionCount == 10)
    #expect(list.worstAlarm == .critical)
    #expect(list.okTitle == "4 more ok, 2 paused, 1 without results")
    #expect(ProbeCount.allCases.map(list.count) == [4, 10, 5, 3])
    let unpinned = ProbeList(try fixtureProbes())
    #expect(unpinned.okTitle == "5 ok, 2 paused, 1 without results")
  }

  @Test func anOpenIncidentKeepsAProbeOutOfTheAcknowledgedGroup() {
    let incidents = [incident(1)]
    let list = ProbeList([
      probe(1, status: .critical, acknowledged: true, alarm: true, incidents: incidents),
      // The server omits `alarm` because the watcher is paused.
      probe(2, status: .critical, acknowledged: true, incidents: incidents),
    ])
    #expect(list.alarms.map(\.id) == [1])
    #expect(list.acknowledged.isEmpty)
    #expect(list.inactive.map(\.id) == [2])
  }

  @Test func aDisabledProbeIsOnlyInactive() {
    let list = ProbeList(
      [
        probe(1, enabled: false), probe(2, enabled: false, status: .attention),
        probe(3, enabled: false, status: .warning, acknowledged: true),
        probe(4, enabled: false, status: nil),
      ], pinned: [1])
    #expect(list.inactive.map(\.id) == [1, 2, 3, 4])
    #expect(list.inactive.allSatisfy { $0.reason == .paused })
    #expect(list.attentionCount == 0)
    #expect(list.okTitle == "4 paused")
  }

  @Test func sortsAcknowledgedProbesLikeAlarms() {
    let list = ProbeList([
      probe(1, "a", status: .unknown, acknowledged: true),
      probe(2, "b", status: .warning, acknowledged: true),
      probe(3, "c", status: .critical, acknowledged: true),
      probe(4, "a", status: .critical, acknowledged: true),
    ])
    #expect(list.acknowledged.map(\.id) == [4, 3, 2, 1])
  }

  @Test func countsAnAttentionProbeWithoutACountAsOne() {
    let list = ProbeList([
      probe(1, status: .attention, attentionCount: 3), probe(2, status: .attention),
    ])
    #expect(list.attentionCount == 4)
  }

  @Test func reportsTheWorstAlarm() {
    let warning = probe(1, status: .warning, alarm: true)
    let unknown = probe(2, status: .unknown, alarm: true)
    #expect(ProbeList([unknown, warning]).worstAlarm == .warning)
    #expect(ProbeList([unknown]).worstAlarm == .unknown)
    #expect(ProbeList([probe(3)]).worstAlarm == nil)
  }
}
