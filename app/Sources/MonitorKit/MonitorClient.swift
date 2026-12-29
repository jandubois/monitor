import Foundation

public enum MonitorError: Error, Equatable, Sendable {
  case cannotConnect(String)
  case tokenRejected
  case httpStatus(Int)
  case unreadableAnswer

  public func title(host: String) -> String {
    switch self {
    case .cannotConnect: "Can't reach \(host)"
    case .tokenRejected: "\(host) rejected the token"
    case .httpStatus(let status): "\(host) answered with HTTP status \(status)"
    case .unreadableAnswer: "Can't read the answer from \(host)"
    }
  }

  public var detail: String {
    switch self {
    case .cannotConnect(let reason): reason
    case .tokenRejected: "Enter the server's limited token in Settings."
    case .httpStatus(300..<400): "The app doesn't follow redirects. Check the server URL."
    case .httpStatus(let status): HTTPURLResponse.localizedString(forStatusCode: status)
    case .unreadableAnswer: "The app expected a list of probes. Check the server URL."
    }
  }
}

/// What the user can tell the server to do.
public enum Command: Hashable, Sendable {
  case run(probeID: Int)
  /// Pauses or resumes the probe. Resuming a probe also runs it.
  case setEnabled(probeID: Int, enabled: Bool)
  /// The status is the `conditionStatus` that the user saw.
  case acknowledge(probeID: Int, status: ProbeStatus)
  case undoAcknowledgement(probeID: Int)
  case acknowledgeIncident(id: Int)

  fileprivate var method: String {
    switch self {
    case .run: "POST"
    case .setEnabled, .acknowledge, .acknowledgeIncident: "PUT"
    case .undoAcknowledgement: "DELETE"
    }
  }

  fileprivate var path: String {
    switch self {
    case .run(let id): "api/probe-configs/\(id)/run"
    case .setEnabled(let id, _): "api/probe-configs/\(id)/enabled"
    case .acknowledge(let id, _), .undoAcknowledgement(let id):
      "api/probe-configs/\(id)/acknowledge"
    case .acknowledgeIncident(let id): "api/incidents/\(id)/acknowledge"
    }
  }

  fileprivate var body: Data? {
    switch self {
    case .setEnabled(_, let enabled): Data(#"{"enabled":\#(enabled)}"#.utf8)
    case .acknowledge(_, let status): Data(#"{"status":"\#(status.rawValue)"}"#.utf8)
    case .run, .undoAcknowledgement, .acknowledgeIncident: nil
    }
  }
}

/// Talks to a monitoring server.
public final class MonitorClient: Sendable {
  private static let timeout: TimeInterval = 10
  private let session: URLSession

  public init(configuration: URLSessionConfiguration = .ephemeral) {
    configuration.urlCache = nil
    configuration.httpCookieStorage = nil
    // The request's own timeout starts again with each piece of data. This one covers the
    // whole request.
    configuration.timeoutIntervalForResource = Self.timeout
    session = URLSession(
      configuration: configuration, delegate: RedirectRefuser(), delegateQueue: nil)
  }

  public func probes(_ settings: ServerSettings) async throws(MonitorError) -> [Probe] {
    try await read("api/probe-configs", settings)
  }

  /// Returns the probe's last results, newest first.
  public func results(
    probeID: Int, _ settings: ServerSettings
  ) async throws(MonitorError) -> [ProbeResult] {
    try await read("api/results/\(probeID)", settings)
  }

  /// Returns the probe's five newest status runs, newest first.
  public func statusRuns(
    probeID: Int, _ settings: ServerSettings
  ) async throws(MonitorError) -> [StatusRun] {
    try await read("api/results/\(probeID)/changes", settings)
  }

  public func send(_ command: Command, _ settings: ServerSettings) async throws(MonitorError) {
    _ = try await answer(command.method, command.path, body: command.body, settings)
  }

  private func read<Answer: Decodable>(
    _ path: String, _ settings: ServerSettings
  ) async throws(MonitorError) -> Answer {
    let data = try await answer("GET", path, settings)
    do {
      return try decodeAnswer(data)
    } catch {
      throw .unreadableAnswer
    }
  }

  private func answer(
    _ method: String, _ path: String, body: Data? = nil, _ settings: ServerSettings
  ) async throws(MonitorError) -> Data {
    var request = URLRequest(
      url: settings.url.appending(path: path), timeoutInterval: Self.timeout)
    request.httpMethod = method
    request.httpBody = body
    request.setValue("Bearer \(settings.token)", forHTTPHeaderField: "Authorization")
    if body != nil { request.setValue("application/json", forHTTPHeaderField: "Content-Type") }

    let data: Data
    let response: URLResponse
    do {
      (data, response) = try await session.data(for: request)
    } catch {
      throw .cannotConnect(error.localizedDescription)
    }
    switch (response as? HTTPURLResponse)?.statusCode {
    case 200: return data
    case 401, 403: throw .tokenRejected
    case let status?: throw .httpStatus(status)
    case nil: throw .unreadableAnswer
    }
  }
}

/// Refuses redirects, because they could send the token to another host.
private final class RedirectRefuser: NSObject, URLSessionTaskDelegate {
  func urlSession(
    _ session: URLSession, task: URLSessionTask,
    willPerformHTTPRedirection response: HTTPURLResponse, newRequest request: URLRequest
  ) async -> URLRequest? {
    nil
  }
}
