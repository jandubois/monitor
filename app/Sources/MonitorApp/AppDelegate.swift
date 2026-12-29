import AppKit
import MonitorKit

@MainActor final class AppDelegate: NSObject, NSApplicationDelegate {
  private let store: MonitorStore
  private let preferences = Preferences()
  private let settingsWindow: SettingsWindow
  private let notifier: Notifier
  private let statusItem: StatusItem
  private var activity: (any NSObjectProtocol)?

  override init() {
    let client = MonitorClient()
    store = MonitorStore(fetch: client.probes)
    settingsWindow = SettingsWindow(store: store, preferences: preferences)
    notifier = Notifier(store: store, preferences: preferences)
    statusItem = StatusItem(
      store: store,
      detail: ProbeDetail(
        store: store, send: client.send, results: client.results, statusRuns: client.statusRuns),
      preferences: preferences, notifier: notifier, openSettings: settingsWindow.show)
  }

  func applicationDidFinishLaunching(_ notification: Notification) {
    NSApp.mainMenu = mainMenu()
    // App Nap would delay the polls, and old statuses would show as current for longer.
    activity = ProcessInfo.processInfo.beginActivity(
      options: .userInitiatedAllowingIdleSystemSleep, reason: "Polling the monitoring server")
    NSWorkspace.shared.notificationCenter.addObserver(
      self, selector: #selector(didWake), name: NSWorkspace.didWakeNotification, object: nil)
    statusItem.install()
    notifier.start { [statusItem] in statusItem.showPopover(probeID: $0) }
    Task {
      let settings = await preferences.loadSettings()
      // The user may have saved new settings while the keychain asked for its password.
      if store.settings == nil { store.configure(settings) }
    }
  }

  /// Shows the probe list when the user opens the app again, such as from Spotlight.
  func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows: Bool) -> Bool {
    // macOS may also call this after a click on a notification. If the popover already shows the
    // probe's details by then, the list must not replace them.
    statusItem.showListUnlessShown()
    return false
  }

  @objc private func didWake() {
    store.wake()
  }

  @objc private func showSettings() {
    settingsWindow.show()
  }

  @objc private func quit() {
    NSApp.terminate(nil)
  }

  /// The menu bar never shows this menu, because the app is an LSUIElement. But without it, key
  /// equivalents such as Cmd-V don't work in the text fields.
  private func mainMenu() -> NSMenu {
    let appMenu = NSMenu()
    appMenu.addItem(
      withTitle: "Settings…", action: #selector(showSettings), keyEquivalent: ","
    ).target = self
    appMenu.addItem(
      withTitle: "Close Window", action: #selector(NSWindow.performClose), keyEquivalent: "w")
    appMenu.addItem(
      withTitle: notifier.permission.quitTitle, action: #selector(quit), keyEquivalent: "q"
    ).target = self

    let editMenu = NSMenu(title: "Edit")
    editMenu.addItem(withTitle: "Undo", action: Selector(("undo:")), keyEquivalent: "z")
    editMenu.addItem(withTitle: "Redo", action: Selector(("redo:")), keyEquivalent: "Z")
    editMenu.addItem(.separator())
    editMenu.addItem(withTitle: "Cut", action: #selector(NSText.cut), keyEquivalent: "x")
    editMenu.addItem(withTitle: "Copy", action: #selector(NSText.copy(_:)), keyEquivalent: "c")
    editMenu.addItem(withTitle: "Paste", action: #selector(NSText.paste), keyEquivalent: "v")
    editMenu.addItem(
      withTitle: "Select All", action: #selector(NSText.selectAll), keyEquivalent: "a")

    let menu = NSMenu()
    for submenu in [appMenu, editMenu] {
      menu.addItem(withTitle: submenu.title, action: nil, keyEquivalent: "").submenu = submenu
    }
    return menu
  }
}

extension AppDelegate: NSMenuItemValidation {
  func validateMenuItem(_ menuItem: NSMenuItem) -> Bool {
    guard menuItem.action == #selector(quit) else { return true }
    menuItem.title = notifier.permission.quitTitle
    return notifier.permission.canQuit
  }
}
