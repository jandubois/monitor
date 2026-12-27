import Foundation

/// Why the app can't use its settings.
public enum SettingsProblem: Error, Equatable, Sendable {
  case missingURL
  case invalidURL
  case missingToken
  case keychain(String)

  public var message: String {
    switch self {
    case .missingURL: "The server URL is missing."
    case .invalidURL: "The server URL must start with http:// or https:// and include a host."
    case .missingToken: "The server's limited token is missing."
    case .keychain(let reason): "Keychain error: \(reason)"
    }
  }
}

public struct ServerSettings: Equatable, Sendable {
  public let url: URL
  public let token: String

  public init(url: URL, token: String) throws(SettingsProblem) {
    self.url = url
    self.token = token.trimmingCharacters(in: .whitespacesAndNewlines)
    if self.token.isEmpty { throw .missingToken }
  }

  /// The host, for messages. `parseURL` rejects a URL without one.
  var host: String { url.host() ?? "the server" }

  public func dashboardURL(probeID: Int) -> URL { url.appending(path: "probes/\(probeID)") }

  public static func parseURL(_ text: String) throws(SettingsProblem) -> URL {
    let text = text.trimmingCharacters(in: .whitespacesAndNewlines)
    if text.isEmpty { throw .missingURL }
    guard let url = URL(string: text, encodingInvalidCharacters: false),
      ["http", "https"].contains(url.scheme?.lowercased()),
      let host = url.host(), !host.isEmpty
    else { throw .invalidURL }
    return url
  }
}
