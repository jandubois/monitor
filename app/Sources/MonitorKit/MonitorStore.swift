import Foundation
import Observation

/// Polls the server and holds what the app may show.
@MainActor @Observable public final class MonitorStore {
  public enum State: Equatable, Sendable {
    case notConfigured(SettingsProblem)
    /// Waits for the settings, or for the first answer since they changed or the Mac woke.
    case connecting
    case current([Probe], Date)
    /// Doesn't contain the probes, so that the app can't show old statuses as current.
    case unreachable(MonitorError, lastUpdate: Date?)
  }

  public typealias Fetch = @Sendable (ServerSettings) async throws(MonitorError) -> [Probe]

  public private(set) var state = State.connecting
  public private(set) var settings: ServerSettings?

  @ObservationIgnored private let fetch: Fetch
  @ObservationIgnored private let now: () -> Date
  @ObservationIgnored private let sleep: @Sendable (Duration) async throws -> Void
  @ObservationIgnored private var polling: Task<Void, Never>?
  @ObservationIgnored private var lastUpdate: Date?
  @ObservationIgnored private var latestFetch = 0
  /// The latest fetch that is done or no longer wanted. If an answer to it or to an earlier fetch
  /// still arrives, it is dropped.
  @ObservationIgnored private var lastFinishedFetch = 0

  public init(
    fetch: @escaping Fetch,
    now: @escaping () -> Date = { .now },
    sleep: @escaping @Sendable (Duration) async throws -> Void = { try await Task.sleep(for: $0) }
  ) {
    self.fetch = fetch
    self.now = now
    self.sleep = sleep
  }

  /// Returns nil if the state isn't current or if the server doesn't have the probe.
  public func probe(_ id: Int) -> Probe? {
    guard case .current(let probes, _) = state else { return nil }
    return probes.first { $0.id == id }
  }

  public func configure(_ result: Result<ServerSettings, SettingsProblem>) {
    lastUpdate = nil
    switch result {
    case .success(let settings):
      self.settings = settings
      state = .connecting
    case .failure(let problem):
      settings = nil
      state = .notConfigured(problem)
    }
    restartPolling()
  }

  /// Hides statuses from before the Mac slept until the server has answered again.
  public func wake() {
    if case .current = state { state = .connecting }
    restartPolling()
  }

  /// Fetches the probes. Afterwards the state comes from this fetch or a later one, unless the
  /// settings have changed or the Mac woke in the meantime.
  public func refresh() async {
    guard let settings else { return }
    latestFetch += 1
    let number = latestFetch
    let newState: State
    do throws(MonitorError) {
      let probes = try await fetch(settings)
      newState = .current(probes, now())
    } catch {
      newState = .unreachable(error, lastUpdate: lastUpdate)
    }
    guard number > lastFinishedFetch else { return }
    lastFinishedFetch = number
    if case .current(_, let date) = newState { lastUpdate = date }
    state = newState
  }

  private func restartPolling() {
    // The new task fetches only when it runs, and an old answer could arrive before that.
    lastFinishedFetch = latestFetch
    polling?.cancel()
    polling = nil
    guard settings != nil else { return }
    polling = Task { [weak self, sleep] in
      while !Task.isCancelled {
        await self?.refresh()
        try? await sleep(.seconds(5))
      }
    }
  }
}
