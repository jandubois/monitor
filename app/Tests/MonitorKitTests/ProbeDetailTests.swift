import Foundation
import Testing

@testable import MonitorKit

// A request that a test doesn't expect waits for an answer forever.
@MainActor @Suite(.timeLimit(.minutes(1))) struct ProbeDetailTests {
  let fetches = Pending<ServerSettings, Result<[Probe], MonitorError>>()
  let commands = Pending<Command, Result<Void, MonitorError>>()
  let loads = Pending<Int, Result<[ProbeResult], MonitorError>>()
  let runLoads = Pending<Int, Result<[StatusRun], MonitorError>>()
  let sleeps = Pending<Duration, Void>()
  let clock = Clock()
  let store: MonitorStore
  let detail: ProbeDetail
  let settings = try! ServerSettings(url: URL(string: "http://nas.local")!, token: "a")
  let start = Date(timeIntervalSince1970: 1_000_000)

  @MainActor final class Clock { var now = Date(timeIntervalSince1970: 2_000_000) }

  init() async throws {
    store = MonitorStore(
      fetch: { [fetches] settings async throws(MonitorError) in
        try await fetches.call(settings).get()
      },
      // The store never polls again on its own.
      sleep: { _ in try await Task.sleep(for: .seconds(1000)) })
    detail = ProbeDetail(
      store: store,
      send: { [commands] command, _ async throws(MonitorError) in
        try await commands.call(command).get()
      },
      results: { [loads] id, _ async throws(MonitorError) in try await loads.call(id).get() },
      statusRuns: { [runLoads] id, _ async throws(MonitorError) in
        try await runLoads.call(id).get()
      },
      now: { [clock] in clock.now },
      sleep: { [sleeps] in await sleeps.call($0) })
    store.configure(.success(settings))
    try await fetches.answer(0, .success([alarm, probe(2)]))
    try await waitUntil { store.probe(1) != nil }
    detail.select(1)
  }

  var alarm: Probe { probe(1, status: .critical, alarm: true, lastRun: start) }

  @Test func followsTheSelectedProbe() async throws {
    #expect(detail.probe == alarm)
    let refresh = Task { await store.refresh() }
    try await fetches.answer(1, .success([probe(1), probe(2)]))
    await refresh.value
    #expect(detail.probe == probe(1))
    let failed = Task { await store.refresh() }
    try await fetches.answer(2, .failure(.tokenRejected))
    await failed.value
    #expect(detail.probe == nil)
  }

  @Test func acknowledgesAndRefreshes() async throws {
    let command = Command.acknowledge(probeID: 1, status: .critical)
    let task = Task { await detail.perform(command) }
    try await waitUntil { commands.inputs == [command] }
    #expect(detail.isPerforming(command))
    // A second click doesn't send the command again.
    await detail.perform(command)
    try await commands.answer(0, .success(()))
    try await fetches.answer(1, .success([probe(1, acknowledged: true)]))
    await task.value
    #expect(commands.inputs == [command])
    #expect(!detail.isPerforming(command))
    #expect(detail.note == nil)
    #expect(detail.probe?.acknowledged == true)
  }

  @Test(arguments: [
    (409, "The status has changed. Nothing was acknowledged."),
    (500, "nas.local answered with HTTP status 500"),
  ])
  func reportsAnErrorAndRefreshes(status: Int, note: String) async throws {
    let task = Task { await detail.perform(.acknowledge(probeID: 1, status: .critical)) }
    try await commands.answer(0, .failure(.httpStatus(status)))
    try await fetches.answer(1, .success([probe(1)]))
    await task.value
    #expect(detail.note == note)
    #expect(detail.probe == probe(1))

    let next = Task { await detail.perform(.acknowledgeIncident(id: 7)) }
    try await waitUntil { commands.inputs.count == 2 }
    #expect(detail.note == nil)
    try await commands.answer(1, .success(()))
    try await fetches.answer(2, .success([probe(1)]))
    await next.value
  }

  @Test func keepsTheNoteOfACommandFromTheListUntilAProbeIsSelected() async throws {
    detail.select(nil)
    let task = Task { await detail.perform(.acknowledge(probeID: 1, status: .critical)) }
    try await commands.answer(0, .failure(.httpStatus(409)))
    try await fetches.answer(1, .success([probe(1)]))
    await task.value
    #expect(detail.note == "The status has changed. Nothing was acknowledged.")
    detail.select(1)
    #expect(detail.note == nil)
  }

  @Test func leavesALostServerToThePopover() async throws {
    let task = Task { await detail.perform(.acknowledge(probeID: 1, status: .critical)) }
    try await commands.answer(0, .failure(.cannotConnect("offline")))
    try await fetches.answer(1, .failure(.cannotConnect("offline")))
    await task.value
    #expect(detail.note == nil)
  }

  @Test func aLateErrorDoesNotShowOnAnotherProbe() async throws {
    let task = Task { await detail.perform(.undoAcknowledgement(probeID: 1)) }
    try await waitUntil { commands.inputs.count == 1 }
    detail.select(2)
    try await commands.answer(0, .failure(.httpStatus(500)))
    try await fetches.answer(1, .success([probe(2)]))
    await task.value
    #expect(detail.note == nil)
  }

  @Test func aRunLastsUntilANewResultArrives() async throws {
    let task = Task { await detail.run(alarm) }
    // The last poll missed a result from before the run.
    let missed = probe(1, lastRun: start + 60)
    try await fetches.answer(1, .success([missed]))
    try await commands.answer(0, .success(()))
    try await sleeps.answer(0, ())
    try await fetches.answer(2, .success([missed]))
    try await waitUntil { sleeps.inputs.count == 2 }
    #expect(detail.isPerforming(.run(probeID: 1)))
    try await sleeps.answer(1, ())
    try await fetches.answer(3, .success([probe(1, lastRun: start + 90)]))
    await task.value
    #expect(!detail.isPerforming(.run(probeID: 1)))
    #expect(commands.inputs == [.run(probeID: 1)])
    #expect(sleeps.inputs == [.seconds(1), .seconds(1)])
    #expect(detail.note == nil)
  }

  @Test func resumingLastsUntilANewResultArrives() async throws {
    let command = Command.setEnabled(probeID: 1, enabled: true)
    let paused = probe(1, enabled: false, lastRun: start)
    let task = Task { await detail.resume(paused) }
    try await fetches.answer(1, .success([paused]))
    try await commands.answer(0, .success(()))
    try await sleeps.answer(0, ())
    try await fetches.answer(2, .success([probe(1, lastRun: start)]))
    try await waitUntil { sleeps.inputs.count == 2 }
    #expect(detail.probe?.enabled == true)
    #expect(detail.isPerforming(command))
    try await sleeps.answer(1, ())
    try await fetches.answer(3, .success([probe(1, lastRun: start + 90)]))
    await task.value
    #expect(!detail.isPerforming(command))
    #expect(commands.inputs == [command])
  }

  @Test func pausingEndsTheWaitForAResult() async throws {
    let task = Task { await detail.run(alarm) }
    try await fetches.answer(1, .success([alarm]))
    try await commands.answer(0, .success(()))
    try await sleeps.answer(0, ())
    try await fetches.answer(2, .success([probe(1, enabled: false, lastRun: start)]))
    await task.value
    #expect(detail.note == nil)
  }

  @Test func pausesAndRefreshes() async throws {
    let command = Command.setEnabled(probeID: 1, enabled: false)
    let task = Task { await detail.perform(command) }
    try await commands.answer(0, .success(()))
    try await fetches.answer(1, .success([probe(1, enabled: false)]))
    await task.value
    #expect(commands.inputs == [command])
    #expect(detail.probe?.enabled == false)
  }

  @Test func givesUpOnARunAfterTheTimeoutPlusTenSeconds() async throws {
    let task = Task { await detail.run(alarm) }
    try await fetches.answer(1, .success([alarm]))
    try await commands.answer(0, .success(()))
    try await waitUntil { sleeps.inputs.count == 1 }
    clock.now += 39
    try await sleeps.answer(0, ())
    try await fetches.answer(2, .success([alarm]))
    try await waitUntil { sleeps.inputs.count == 2 }
    clock.now += 1
    try await sleeps.answer(1, ())
    try await fetches.answer(3, .success([alarm]))
    await task.value
    #expect(detail.note == "No result yet")
    #expect(!detail.isPerforming(.run(probeID: 1)))
  }

  @Test func reportsThatARunFailedToStart() async throws {
    let task = Task { await detail.run(alarm) }
    try await fetches.answer(1, .success([alarm]))
    try await commands.answer(0, .failure(.httpStatus(404)))
    try await fetches.answer(2, .success([alarm]))
    await task.value
    #expect(detail.note == "nas.local answered with HTTP status 404")
    #expect(sleeps.inputs.isEmpty)
  }

  @Test func aRunEndsWhenTheServerChanges() async throws {
    let task = Task { await detail.run(alarm) }
    try await fetches.answer(1, .success([alarm]))
    try await commands.answer(0, .success(()))
    try await waitUntil { sleeps.inputs.count == 1 }
    store.configure(
      .success(try ServerSettings(url: URL(string: "http://other")!, token: "b")))
    try await fetches.answer(2, .success([probe(1)]))
    try await sleeps.answer(0, ())
    await task.value
    #expect(detail.note == nil)
    #expect(fetches.inputs.count == 3)
  }

  @Test func loadsTheHistory() async throws {
    #expect(detail.history == .loading)
    let task = Task { await detail.loadHistory() }
    let result = ProbeResult(status: .critical, executedAt: start)
    let run = StatusRun(status: .critical, since: start - 60, isStartKnown: true)
    // Neither request waits for the other's answer.
    try await waitUntil { loads.inputs == [1] && runLoads.inputs == [1] }
    try await loads.answer(0, .success([result]))
    for _ in 0..<100 { await Task.yield() }
    #expect(detail.history == .loading)
    try await runLoads.answer(0, .success([run]))
    await task.value
    #expect(detail.history == .loaded([result], [run]))
    detail.select(2)
    #expect(detail.history == .loading)
  }

  @Test(arguments: [true, false])
  func reportsThatTheHistoryFailedToLoad(resultsFail: Bool) async throws {
    let task = Task { await detail.loadHistory() }
    try await loads.answer(0, resultsFail ? .failure(.httpStatus(500)) : .success([]))
    try await runLoads.answer(0, resultsFail ? .success([]) : .failure(.httpStatus(500)))
    await task.value
    #expect(detail.history == .failed("No history: nas.local answered with HTTP status 500"))
  }

  @Test func dropsTheHistoryOfAProbeThatIsNoLongerSelected() async throws {
    let task = Task { await detail.loadHistory() }
    try await waitUntil { loads.inputs.count == 1 }
    detail.select(2)
    try await loads.answer(0, .success([ProbeResult(status: .critical, executedAt: start)]))
    try await runLoads.answer(0, .success([]))
    await task.value
    #expect(detail.history == .loading)
  }

  @Test func dropsAnOlderHistoryOfTheSameProbe() async throws {
    let old = Task { await detail.loadHistory() }
    try await waitUntil { loads.inputs.count == 1 && runLoads.inputs.count == 1 }
    let new = Task { await detail.loadHistory() }
    try await loads.answer(1, .success([]))
    try await runLoads.answer(1, .success([]))
    await new.value
    try await loads.answer(0, .success([]))
    try await runLoads.answer(0, .failure(.httpStatus(500)))
    await old.value
    #expect(detail.history == .loaded([], []))
  }
}
