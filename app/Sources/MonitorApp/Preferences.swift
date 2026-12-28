import Foundation
import MonitorKit
import Observation

/// What the app keeps between launches. The token is in the keychain, and everything else is in
/// UserDefaults.
@MainActor @Observable final class Preferences {
  private static let serverURLKey = "serverURL"
  private static let okFoldedKey = "okFolded"
  private static let notificationMemoryKey = "notificationMemory"

  /// Whether the section with the ok and inactive probes is collapsed to its title.
  var isOKFolded: Bool {
    didSet { UserDefaults.standard.set(isOKFolded, forKey: Self.okFoldedKey) }
  }

  init() {
    isOKFolded = UserDefaults.standard.bool(forKey: Self.okFoldedKey)
  }

  var serverURL: String {
    UserDefaults.standard.string(forKey: Self.serverURLKey) ?? ""
  }

  /// Empty if the app hasn't stored one yet or can't read it.
  var notificationMemory: NotificationMemory {
    get {
      UserDefaults.standard.data(forKey: Self.notificationMemoryKey)
        .flatMap { try? JSONDecoder().decode(NotificationMemory.self, from: $0) }
        ?? NotificationMemory()
    }
    set {
      UserDefaults.standard.set(
        try? JSONEncoder().encode(newValue), forKey: Self.notificationMemoryKey)
    }
  }

  /// Doesn't block the main thread, because the keychain can ask the user for its password.
  func loadSettings() async -> Result<ServerSettings, SettingsProblem> {
    let text = serverURL
    return await Task.detached {
      Result { () throws(SettingsProblem) in
        let url = try ServerSettings.parseURL(text)
        return try ServerSettings(url: url, token: try TokenKeychain.read(account: url) ?? "")
      }
    }.value
  }

  func save(_ settings: ServerSettings) throws(SettingsProblem) {
    try TokenKeychain.write(settings.token, account: settings.url)
    UserDefaults.standard.set(settings.url.absoluteString, forKey: Self.serverURLKey)
  }
}
