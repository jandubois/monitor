import Foundation
import MonitorKit
import Security

/// Keeps the token of each server in the login keychain.
enum TokenKeychain {
  static func read(account: URL) throws(SettingsProblem) -> String? {
    var query = item(account)
    query[kSecReturnData] = true
    var result: CFTypeRef?
    let status = SecItemCopyMatching(query as CFDictionary, &result)
    if status == errSecItemNotFound { return nil }
    try check(status)
    return (result as? Data).map { String(decoding: $0, as: UTF8.self) }
  }

  static func write(_ token: String, account: URL) throws(SettingsProblem) {
    let query = item(account)
    let value = [kSecValueData: Data(token.utf8)]
    var status = SecItemUpdate(query as CFDictionary, value as CFDictionary)
    if status == errSecItemNotFound {
      status = SecItemAdd(query.merging(value) { $1 } as CFDictionary, nil)
    }
    try check(status)
  }

  private static func item(_ account: URL) -> [CFString: Any] {
    [
      kSecClass: kSecClassGenericPassword,
      kSecAttrService: Bundle.main.bundleIdentifier ?? "com.jandubois.monitor.app",
      kSecAttrAccount: account.absoluteString,
    ]
  }

  private static func check(_ status: OSStatus) throws(SettingsProblem) {
    guard status != errSecSuccess else { return }
    let message = SecCopyErrorMessageString(status, nil) as String?
    throw .keychain(message ?? "error \(status)")
  }
}
