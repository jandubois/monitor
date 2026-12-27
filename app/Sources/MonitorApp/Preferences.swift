import Foundation
import MonitorKit
import Observation

/// What the app keeps between launches. The URL and the pins are in UserDefaults, and the
/// token is in the keychain.
@MainActor @Observable final class Preferences {
  private static let serverURLKey = "serverURL"
  private static let pinnedKey = "pinnedProbes"

  private(set) var pinned: Set<Int>

  init() {
    pinned = Set(UserDefaults.standard.array(forKey: Self.pinnedKey) as? [Int] ?? [])
  }

  var serverURL: String {
    UserDefaults.standard.string(forKey: Self.serverURLKey) ?? ""
  }

  func setPinned(_ isPinned: Bool, probe: Probe) {
    if isPinned { pinned.insert(probe.id) } else { pinned.remove(probe.id) }
    UserDefaults.standard.set(pinned.sorted(), forKey: Self.pinnedKey)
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
