/// Whether macOS lets the app send notifications.
public struct NotificationPermission: Equatable, Sendable {
  public enum Answer: Sendable {
    case none, denied, allowed
  }

  public enum Problem: Equatable, Sendable {
    /// The user can turn notifications on in System Settings.
    case off
    /// The request failed, and the user hasn't allowed or denied notifications.
    case refused(String)

    public var message: String {
      switch self {
      case .off: "Notifications are off."
      case .refused(let reason): "Notifications don't work: \(reason)"
      }
    }
  }

  public var answer = Answer.none
  public var isRequesting = false
  /// Why the last request failed.
  public var requestError: String?

  public init() {}

  public var problem: Problem? {
    switch answer {
    case .none: requestError.map(Problem.refused)
    case .denied: .off
    case .allowed: nil
    }
  }

  /// If the app quits while the prompt is open, macOS records "denied" and doesn't ask again.
  public var canQuit: Bool { !isRequesting || answer != .none }

  public var quitTitle: String {
    canQuit ? "Quit Monitor" : "Quit Monitor (answer the notification prompt first)"
  }
}
