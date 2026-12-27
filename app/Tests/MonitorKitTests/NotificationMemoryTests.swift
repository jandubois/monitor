import Foundation
import Testing

@testable import MonitorKit

@Suite struct NotificationMemoryTests {
  static let statuses: [ProbeStatus] = [.ok, .attention, .unknown, .warning, .critical]
  let server = URL(string: "http://nas.local:8080")!
  let now = Date(timeIntervalSince1970: 1_798_356_609)

  func update(_ memory: inout NotificationMemory, _ probes: Probe...) -> [ProbeNotification] {
    memory.update(with: probes, from: server, at: now)
  }

  func memory(of probes: Probe...) -> NotificationMemory {
    var memory = NotificationMemory()
    _ = memory.update(with: probes, from: server, at: now)
    return memory
  }

  /// An enabled probe with the fields that the server sends for its condition.
  func active(
    _ status: ProbeStatus, acknowledged: Bool = false, incidents: [Incident]? = nil
  ) -> Probe {
    let isAlarm = ![.ok, .attention].contains(status) && !acknowledged
    return probe(
      1, status: incidents == nil ? status : .critical, condition: status,
      acknowledged: acknowledged ? true : nil, alarm: isAlarm || incidents != nil ? true : nil,
      incidents: incidents)
  }

  func paused(_ status: ProbeStatus, incidents: [Incident]? = nil) -> Probe {
    probe(1, enabled: false, status: status, incidents: incidents)
  }

  /// Each character stands for a change from `old` to the status at the same position in
  /// `statuses`. A means that it sends an alarm unless the user has acknowledged it, R that it
  /// sends a recovery, and - that it doesn't send anything.
  @Test(arguments: [
    (ProbeStatus.ok, "--AAA"), (.attention, "--AAA"), (.unknown, "RR-AA"), (.warning, "RR--A"),
    (.critical, "RR---"),
  ])
  func comparesTheStatusWithTheLastOne(old: ProbeStatus, expected: String) {
    for (new, letter) in zip(Self.statuses, expected) {
      for acknowledged in [false, true] where letter != "R" || !acknowledged {
        var memory = memory(of: active(old))
        let sent = update(&memory, active(new, acknowledged: acknowledged))
        let subtitle: String? =
          switch letter {
          case "A" where !acknowledged: new.rawValue
          case "R": "\(new.rawValue), was \(old.rawValue)"
          default: nil
          }
        #expect(sent.map(\.subtitle) == [subtitle].compactMap(\.self), "\(old) to \(new)")
        #expect(memory == self.memory(of: active(new)), "\(old) to \(new)")
      }
    }
  }

  @Test func anAcknowledgedAlarmStillRecovers() {
    var memory = memory(of: active(.ok))
    #expect(update(&memory, active(.critical, acknowledged: true)).isEmpty)
    #expect(update(&memory, active(.ok)).map(\.subtitle) == ["ok, was critical"])
  }

  @Test func undoingAnAcknowledgementIsSilent() {
    var memory = memory(of: active(.critical, acknowledged: true))
    #expect(update(&memory, active(.critical)).isEmpty)
  }

  @Test func reportsEachNewIncidentOnce() {
    var memory = memory(of: active(.ok, incidents: [incident(3)]))
    // The server lists the newest incident first.
    let open = [incident(5, "Five"), incident(4, "Four"), incident(3)]
    #expect(update(&memory, active(.ok, incidents: open)).map(\.body) == ["Four", "Five"])
    #expect(update(&memory, active(.ok, incidents: open)).isEmpty)
    #expect(update(&memory, active(.ok)).isEmpty)
    #expect(update(&memory, active(.ok, incidents: [incident(4)])).isEmpty)
  }

  @Test func reportsAnAlarmAndAnIncidentTogether() {
    var memory = memory(of: active(.ok))
    let sent = update(&memory, active(.warning, incidents: [incident(1)]))
    #expect(sent.map(\.subtitle) == ["warning", "Incident"])
  }

  @Test func pausingAndResumingDoesNotRepeatAnAlarm() {
    let incidents = [incident(1)]
    var memory = memory(of: active(.critical, incidents: incidents))
    #expect(update(&memory, paused(.critical, incidents: incidents)).isEmpty)
    #expect(update(&memory, paused(.ok)).isEmpty)
    #expect(update(&memory, active(.critical, incidents: incidents)).isEmpty)
  }

  @Test func reportsAChangeDuringAPauseOnceTheProbeResumes() {
    var memory = memory(of: active(.critical))
    #expect(update(&memory, paused(.ok, incidents: [incident(1)])).isEmpty)
    let sent = update(&memory, active(.ok, incidents: [incident(1)]))
    #expect(sent.map(\.subtitle) == ["ok, was critical", "Incident"])
  }

  @Test func theFirstAnswerFromAServerIsSilent() throws {
    let alarm = active(.critical, incidents: [incident(1)])
    var memory = NotificationMemory()
    #expect(update(&memory, alarm).isEmpty)
    #expect(update(&memory, alarm).isEmpty)

    let other = try #require(URL(string: "http://other.local"))
    let worse = active(.critical, incidents: [incident(2)])
    let first = memory.update(with: [worse], from: other, at: now)
    #expect(first.isEmpty)
    let second = memory.update(with: [active(.ok)], from: other, at: now)
    #expect(second.map(\.subtitle) == ["ok, was critical"])
  }

  @Test func aNewProbeCountsAsPreviouslyOk() {
    // The server's first answer didn't have any probes.
    var memory = memory()
    let sent = update(&memory, active(.critical, incidents: [incident(1)]))
    #expect(sent.map(\.subtitle) == ["critical", "Incident"])
  }

  @Test func aNewProbeThatIsPausedReportsItsAlarmOnceItResumes() {
    var memory = memory()
    #expect(update(&memory, paused(.critical)).isEmpty)
    #expect(update(&memory, active(.critical)).map(\.subtitle) == ["critical"])
  }

  @Test func forgetsAProbeThatTheServerNoLongerLists() {
    var memory = memory(of: active(.critical))
    #expect(update(&memory).isEmpty)
    #expect(memory == self.memory())
  }

  @Test func anIncidentWithoutAResultKeepsTheLastStatus() throws {
    var memory = memory(of: active(.critical))
    let withoutResult = try decodeProbe(
      #""status": "critical", "alarm": true, "incidents": [{"id": 1, "summary": "Lost a file"}]"#)
    #expect(update(&memory, withoutResult).map(\.subtitle) == ["Incident"])
    #expect(update(&memory, active(.critical)).isEmpty)
  }

  @Test func survivesARestart() throws {
    let before = memory(of: active(.critical, incidents: [incident(7)]))
    let data = try JSONEncoder().encode(before)
    var memory = try JSONDecoder().decode(NotificationMemory.self, from: data)
    #expect(memory == before)
    let sent = update(&memory, active(.ok, incidents: [incident(8), incident(7)]))
    #expect(sent.map(\.subtitle) == ["ok, was critical", "Incident"])
  }

  @Test func describesAnAlarmItsRecoveryAndAnIncident() {
    var memory = memory(of: probe(4, "Backup", watcher: "nas"))
    let failed = probe(
      4, "Backup", watcher: "nas", status: .critical, alarm: true,
      incidents: [incident(9, "Lost a file")], summary: "Disk full")
    #expect(
      update(&memory, failed) == [
        ProbeNotification(
          id: "probe-4", probeID: 4, title: "Backup on nas", subtitle: "critical",
          body: "Disk full", hasSound: true),
        ProbeNotification(
          id: "incident-9", probeID: 4, title: "Backup on nas", subtitle: "Incident",
          body: "Lost a file", hasSound: true),
      ])
    #expect(
      update(&memory, probe(4, "Backup", watcher: "nas", summary: "Done")) == [
        ProbeNotification(
          id: "probe-4", probeID: 4, title: "Backup on nas", subtitle: "ok, was critical",
          body: "Done", hasSound: false)
      ])
  }

  @Test func anOverdueAlarmShowsTheAgeOfTheLastResult() {
    func sent(lastRun: Date?) -> [String] {
      var memory = memory()
      let overdue = probe(
        1, status: .critical, overdue: true, alarm: true, summary: "All fine", lastRun: lastRun)
      return update(&memory, overdue).flatMap { [$0.subtitle, $0.body] }
    }
    #expect(sent(lastRun: now - 7200) == ["critical, overdue", "The last result is 2h old."])
    #expect(sent(lastRun: nil) == ["critical, overdue", "No results yet"])
  }
}
