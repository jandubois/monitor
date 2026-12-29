import Foundation
import Observation

/// The selected probe, its history, and the user's commands.
@MainActor @Observable public final class ProbeDetail {
  public enum History: Equatable, Sendable {
    case loading
    /// The probe's last results and status runs, newest first.
    case loaded([ProbeResult], [StatusRun])
    case failed(String)
  }

  public typealias Send =
    @Sendable (Command, ServerSettings) async throws(MonitorError) -> Void
  public typealias Load<Answer> =
    @Sendable (_ probeID: Int, ServerSettings) async throws(MonitorError) -> Answer

  /// Nil if no probe is selected.
  public private(set) var probeID: Int?
  public private(set) var history = History.loading
  /// The problem with the last command for the selected probe, or with the last command from the
  /// list if no probe is selected.
  public private(set) var note: String?
  private var performing: Set<Command> = []

  @ObservationIgnored private let store: MonitorStore
  @ObservationIgnored private let send: Send
  @ObservationIgnored private let results: Load<[ProbeResult]>
  @ObservationIgnored private let statusRuns: Load<[StatusRun]>
  @ObservationIgnored private let now: () -> Date
  @ObservationIgnored private let sleep: @Sendable (Duration) async throws -> Void
  /// The number of the latest load. Answers to all earlier ones are dropped.
  @ObservationIgnored private var latestLoad = 0

  public init(
    store: MonitorStore, send: @escaping Send, results: @escaping Load<[ProbeResult]>,
    statusRuns: @escaping Load<[StatusRun]>,
    now: @escaping () -> Date = { .now },
    sleep: @escaping @Sendable (Duration) async throws -> Void = { try await Task.sleep(for: $0) }
  ) {
    self.store = store
    self.send = send
    self.results = results
    self.statusRuns = statusRuns
    self.now = now
    self.sleep = sleep
  }

  /// The selected probe as of the last poll. Nil if its status isn't current or if the server
  /// no longer has the probe.
  public var probe: Probe? { probeID.flatMap(store.probe) }

  public func select(_ probeID: Int?) {
    self.probeID = probeID
    history = .loading
    note = nil
    latestLoad += 1
  }

  public func loadHistory() async {
    guard let probeID, let settings = store.settings else { return }
    latestLoad += 1
    let number = latestLoad
    async let newResults = Self.answer(of: results, probeID, settings)
    async let newRuns = Self.answer(of: statusRuns, probeID, settings)
    let newHistory: History
    do throws(MonitorError) {
      newHistory = .loaded(try await newResults.get(), try await newRuns.get())
    } catch {
      newHistory = .failed("No history: \(error.title(host: settings.host))")
    }
    // Don't show the error of a cancelled load. The view that asked for it is gone, or loads the
    // history again.
    guard number == latestLoad, !Task.isCancelled else { return }
    history = newHistory
  }

  /// Returns the answer or the error. An `async let` that throws would lose the error's type.
  private nonisolated static func answer<Answer>(
    of load: Load<Answer>, _ probeID: Int, _ settings: ServerSettings
  ) async -> Result<Answer, MonitorError> {
    do throws(MonitorError) {
      return .success(try await load(probeID, settings))
    } catch {
      return .failure(error)
    }
  }

  public func isPerforming(_ command: Command) -> Bool { performing.contains(command) }

  /// Sends a command, then refreshes the store.
  public func perform(_ command: Command) async {
    await perform(command) { settings throws(MonitorError) in
      try await self.send(command, settings)
      await self.store.refresh()
      return nil
    }
  }

  /// Runs the probe and waits for a new result.
  public func run(_ probe: Probe) async {
    await performAndWait(.run(probeID: probe.id), for: probe)
  }

  /// Resumes the paused probe. The server then runs it, so this waits for a new result too.
  public func resume(_ probe: Probe) async {
    await performAndWait(.setEnabled(probeID: probe.id, enabled: true), for: probe)
  }

  /// Sends a command that makes the server run the probe, and waits for a new result. A result is
  /// new if its time differs from the previous result's, so this Mac's clock doesn't have to agree
  /// with the watcher's. But the server stores times in whole seconds. If both results are from the
  /// same second, the new one goes unnoticed, and the note says "No result yet".
  private func performAndWait(_ command: Command, for probe: Probe) async {
    await perform(command) { settings throws(MonitorError) in
      // The last poll may have missed a result, which would look like the result of this command.
      await self.store.refresh()
      let previous = (self.store.probe(probe.id) ?? probe).lastExecutedAt
      try await self.send(command, settings)
      let deadline = self.now() + Double(probe.timeoutSeconds + 10)
      repeat {
        try? await self.sleep(.seconds(1))
        guard self.store.settings == settings else { return nil }
        await self.store.refresh()
        if let current = self.store.probe(probe.id) {
          // The user may have paused the probe in the meantime.
          guard current.enabled else { return nil }
          if let last = current.lastExecutedAt, last != previous { return nil }
        }
      } while self.now() < deadline
      return "No result yet"
    }
  }

  /// Does the work unless the same command is still running. The work returns what to tell the
  /// user, if anything, and leaves the store up to date unless it throws.
  private func perform(
    _ command: Command, work: (ServerSettings) async throws(MonitorError) -> String?
  ) async {
    guard let settings = store.settings, performing.insert(command).inserted else { return }
    defer { performing.remove(command) }
    let probeID = probeID
    func show(_ note: String?) {
      if self.probeID == probeID, store.settings == settings { self.note = note }
    }
    show(nil)
    do throws(MonitorError) {
      if let note = try await work(settings) { show(note) }
    } catch {
      await store.refresh()
      // Without current statuses, the popover shows the store's error instead of the probe.
      guard case .current = store.state else { return }
      show(
        error == .httpStatus(409)
          ? "The status has changed. Nothing was acknowledged." : error.title(host: settings.host))
    }
  }
}
