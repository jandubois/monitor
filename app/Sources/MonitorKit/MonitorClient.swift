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

/// Reads the probes from a monitoring server.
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
    var request = URLRequest(
      url: settings.url.appending(path: "api/probe-configs"), timeoutInterval: Self.timeout)
    request.setValue("Bearer \(settings.token)", forHTTPHeaderField: "Authorization")

    let data: Data
    let response: URLResponse
    do {
      (data, response) = try await session.data(for: request)
    } catch {
      throw .cannotConnect(error.localizedDescription)
    }
    switch (response as? HTTPURLResponse)?.statusCode {
    case 200: break
    case 401, 403: throw .tokenRejected
    case let status?: throw .httpStatus(status)
    case nil: throw .unreadableAnswer
    }
    do {
      return try Probe.decodeList(data)
    } catch {
      throw .unreadableAnswer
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
