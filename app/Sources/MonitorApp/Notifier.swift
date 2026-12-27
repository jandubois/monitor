import AppKit
import MonitorKit
import OSLog
import Observation
import UserNotifications

private let logger = Logger(
  subsystem: Bundle.main.bundleIdentifier ?? "com.jandubois.monitor.app",
  category: "notifications")

/// Sends macOS notifications about the probes, and holds the permission to do so.
@MainActor @Observable final class Notifier: NSObject {
  nonisolated private static let probeIDKey = "probeID"

  private(set) var permission = NotificationPermission()

  @ObservationIgnored private let store: MonitorStore
  @ObservationIgnored private let preferences: Preferences
  @ObservationIgnored private var openProbe: ((Int) -> Void)?
  @ObservationIgnored private var updates: Task<Void, Never>?
  @ObservationIgnored private var hasCheckedPermission = false

  init(store: MonitorStore, preferences: Preferences) {
    self.store = store
    self.preferences = preferences
  }

  /// Must run before applicationDidFinishLaunching returns. Otherwise, macOS doesn't deliver the
  /// click that launched the app.
  func start(openProbe: @escaping (Int) -> Void) {
    self.openProbe = openProbe
    UNUserNotificationCenter.current().delegate = self
    updates = Task { [weak self, store] in
      await self?.readPermission()
      for await _ in Observations({ store.state }) { self?.update() }
    }
  }

  func readPermission() async {
    let settings = await UNUserNotificationCenter.current().notificationSettings()
    permission.answer =
      switch settings.authorizationStatus {
      case .notDetermined: .none
      case .denied: .denied
      default: .allowed
      }
  }

  func openSystemSettings() {
    let page = "x-apple.systempreferences:com.apple.Notifications-Settings.extension"
    guard let id = Bundle.main.bundleIdentifier, let url = URL(string: "\(page)?id=\(id)")
    else { return }
    NSWorkspace.shared.open(url)
  }

  private func update() {
    guard case .current(let probes, let date) = store.state, let server = store.settings?.url
    else { return }
    var memory = preferences.notificationMemory
    let notifications = memory.update(with: probes, from: server, at: date)
    // Store the memory before sending. If the app dies in between, the notifications are lost, but
    // the menu bar still shows the alarms. In the other order, every launch could send the same
    // notifications again.
    preferences.notificationMemory = memory
    notifications.forEach(send)
    if !hasCheckedPermission {
      hasCheckedPermission = true
      Task { await requestPermission() }
    }
  }

  private func requestPermission() async {
    guard permission.answer == .none else { return }
    permission.isRequesting = true
    do {
      _ = try await UNUserNotificationCenter.current().requestAuthorization(
        options: [.alert, .sound])
    } catch {
      logger.error("Permission request failed: \(error.localizedDescription, privacy: .public)")
      permission.requestError = error.localizedDescription
    }
    await readPermission()
    permission.isRequesting = false
  }

  private func send(_ notification: ProbeNotification) {
    let content = UNMutableNotificationContent()
    content.title = notification.title
    content.subtitle = notification.subtitle
    content.body = notification.body
    content.sound = notification.hasSound ? .default : nil
    content.userInfo = [Self.probeIDKey: notification.probeID]
    let request = UNNotificationRequest(
      identifier: notification.id, content: content, trigger: nil)
    // The system can call the handler on a background thread.
    UNUserNotificationCenter.current().add(request) { @Sendable error in
      guard let error else { return }
      logger.error("Notification failed: \(error.localizedDescription, privacy: .public)")
    }
  }
}

extension Notifier: UNUserNotificationCenterDelegate {
  // Without this method, macOS doesn't show notifications while the app is active.
  nonisolated func userNotificationCenter(
    _ center: UNUserNotificationCenter, willPresent notification: UNNotification,
    withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void
  ) {
    completionHandler([.banner, .list, .sound])
  }

  nonisolated func userNotificationCenter(
    _ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse,
    withCompletionHandler completionHandler: @escaping () -> Void
  ) {
    let userInfo = response.notification.request.content.userInfo
    if let probeID = userInfo[Self.probeIDKey] as? Int {
      Task { @MainActor in openProbe?(probeID) }
    }
    completionHandler()
  }
}
