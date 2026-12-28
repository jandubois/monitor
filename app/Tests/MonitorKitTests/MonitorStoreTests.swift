import Foundation
import Testing

@testable import MonitorKit

/// Holds each call until the test answers it.
@MainActor final class Pending<Input: Sendable, Output: Sendable> {
  private(set) var inputs: [Input] = []
  private var waiting: [Int: CheckedContinuation<Output, Never>] = [:]

  func call(_ input: Input) async -> Output {
    inputs.append(input)
    let index = inputs.count - 1
    return await withCheckedContinuation { waiting[index] = $0 }
  }

  /// Waits until call number `index` has been made, then answers it.
  func answer(_ index: Int, _ output: Output) async throws {
    try await waitUntil { waiting[index] != nil }
    waiting.removeValue(forKey: index)?.resume(returning: output)
  }
}

@MainActor func waitUntil(_ condition: () -> Bool) async throws {
  for _ in 0..<10_000 where !condition() { await Task.yield() }
  try #require(condition())
}

@MainActor @Suite struct MonitorStoreTests {
  typealias Answer = Result<[Probe], MonitorError>
  let fetches = Pending<ServerSettings, Answer>()
  let sleeps = Pending<Duration, Void>()
  let store: MonitorStore
  let date = Date(timeIntervalSince1970: 1_000_000)
  let first = try! ServerSettings(url: URL(string: "http://first")!, token: "a")
  let second = try! ServerSettings(url: URL(string: "http://second")!, token: "b")
  let failure = MonitorError.cannotConnect("offline")

  init() {
    store = MonitorStore(
      fetch: { [fetches] settings async throws(MonitorError) in
        try await fetches.call(settings).get()
      },
      now: { [date] in date },
      sleep: { [sleeps] in await sleeps.call($0) })
  }

  @Test func pollsAtOnceAndEvery5Seconds() async throws {
    store.configure(.success(first))
    #expect(store.state == .connecting)
    try await fetches.answer(0, .success([probe(1)]))
    try await waitUntil { store.state == .current([probe(1)], date) }
    try await sleeps.answer(0, ())
    #expect(sleeps.inputs == [.seconds(5)])
    try await fetches.answer(1, .success([probe(2)]))
    try await waitUntil { store.state == .current([probe(2)], date) }
  }

  @Test func aFailureHidesTheList() async throws {
    store.configure(.success(first))
    try await fetches.answer(0, .success([probe(1)]))
    try await sleeps.answer(0, ())
    try await fetches.answer(1, .failure(failure))
    try await waitUntil { store.state == .unreachable(failure, lastUpdate: date) }
  }

  @Test func aFailedFirstPollHasNoLastUpdate() async throws {
    store.configure(.success(first))
    try await fetches.answer(0, .failure(failure))
    try await waitUntil { store.state == .unreachable(failure, lastUpdate: nil) }
  }

  @Test func wakingHidesTheListAndPollsAtOnce() async throws {
    store.configure(.success(first))
    try await fetches.answer(0, .success([probe(1)]))
    try await waitUntil { store.state == .current([probe(1)], date) }
    store.wake()
    #expect(store.state == .connecting)
    try await fetches.answer(1, .failure(failure))
    try await waitUntil { store.state == .unreachable(failure, lastUpdate: date) }
  }

  @Test func dropsAnAnswerFromBeforeSleep() async throws {
    store.configure(.success(first))
    try await waitUntil { fetches.inputs.count == 1 }
    store.wake()
    try await fetches.answer(0, .success([probe(1)]))
    try await fetches.answer(1, .success([probe(2)]))
    try await waitUntil { store.state != .connecting }
    #expect(store.state == .current([probe(2)], date))
  }

  @Test func dropsAnAnswerForOldSettings() async throws {
    store.configure(.success(first))
    try await waitUntil { fetches.inputs.count == 1 }
    store.configure(.success(second))
    try await fetches.answer(1, .success([probe(2)]))
    try await waitUntil { store.state == .current([probe(2)], date) }
    try await fetches.answer(0, .success([probe(1)]))
    for _ in 0..<100 { await Task.yield() }
    #expect(store.state == .current([probe(2)], date))
    #expect(fetches.inputs == [first, second])
  }

  @Test func newSettingsForgetTheLastUpdate() async throws {
    store.configure(.success(first))
    try await fetches.answer(0, .success([probe(1)]))
    try await waitUntil { store.state == .current([probe(1)], date) }
    store.configure(.success(second))
    #expect(store.state == .connecting)
    try await fetches.answer(1, .failure(failure))
    try await waitUntil { store.state == .unreachable(failure, lastUpdate: nil) }
  }

  @Test func anOlderAnswerDoesNotReplaceANewerOne() async throws {
    store.configure(.success(first))
    try await waitUntil { fetches.inputs.count == 1 }
    let refresh = Task { await store.refresh() }
    try await fetches.answer(1, .success([probe(2)]))
    await refresh.value
    try await fetches.answer(0, .failure(failure))
    // The poll goes to sleep once it has handled its answer.
    try await waitUntil { sleeps.inputs.count == 1 }
    #expect(store.state == .current([probe(2)], date))
  }

  @Test func usesAnAnswerWhileANewerFetchIsWaiting() async throws {
    store.configure(.success(first))
    try await waitUntil { fetches.inputs.count == 1 }
    let refresh = Task { await store.refresh() }
    try await waitUntil { fetches.inputs.count == 2 }
    try await fetches.answer(0, .success([probe(1)]))
    try await waitUntil { store.state == .current([probe(1)], date) }
    try await fetches.answer(1, .success([probe(2)]))
    await refresh.value
    #expect(store.state == .current([probe(2)], date))
  }

  @Test func doesNotPollWithoutSettings() async throws {
    store.configure(.success(first))
    try await fetches.answer(0, .success([probe(1)]))
    store.configure(.failure(.missingToken))
    await store.refresh()
    store.wake()
    for _ in 0..<100 { await Task.yield() }
    #expect(store.state == .notConfigured(.missingToken))
    #expect(fetches.inputs.count == 1)
  }
}
