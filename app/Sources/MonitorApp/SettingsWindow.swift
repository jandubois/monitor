import AppKit
import MonitorKit
import SwiftUI

@MainActor final class SettingsWindow {
  private let store: MonitorStore
  private let preferences: Preferences
  private var window: NSWindow?

  init(store: MonitorStore, preferences: Preferences) {
    self.store = store
    self.preferences = preferences
  }

  func show() {
    if window?.isVisible != true {
      let view = SettingsView(
        url: preferences.serverURL, token: store.settings?.token ?? "",
        save: { [weak self] settings throws(SettingsProblem) in try self?.save(settings) })
      let window = NSWindow(contentViewController: NSHostingController(rootView: view))
      window.title = "Monitor Settings"
      window.styleMask = [.titled, .closable]
      window.isReleasedWhenClosed = false
      window.center()
      self.window = window
    }
    NSApp.activate()
    window?.makeKeyAndOrderFront(nil)
  }

  private func save(_ settings: ServerSettings) throws(SettingsProblem) {
    try preferences.save(settings)
    store.configure(.success(settings))
    window?.close()
  }
}

struct SettingsView: View {
  @State var url: String
  @State var token: String
  let save: (ServerSettings) throws(SettingsProblem) -> Void
  @State private var problem: SettingsProblem?

  var body: some View {
    VStack(alignment: .leading, spacing: 12) {
      Form {
        TextField("Server URL:", text: $url, prompt: Text(verbatim: "http://monitor.local:8080"))
          .accessibilityLabel("Server URL")
        SecureField("Limited token:", text: $token)
          .accessibilityLabel("Limited token")
      }
      Text(
        """
        Use the server's limited token (LIMITED_TOKEN). The admin token can run commands on \
        every watcher.
        """
      )
      .font(.callout)
      .foregroundStyle(.secondary)
      .fixedSize(horizontal: false, vertical: true)
      if let problem {
        Text(problem.message)
          .foregroundStyle(.red)
          .fixedSize(horizontal: false, vertical: true)
      }
      HStack {
        Spacer()
        Button("Save", action: submit).keyboardShortcut(.defaultAction)
      }
    }
    .padding(20)
    .frame(width: 420)
  }

  private func submit() {
    do throws(SettingsProblem) {
      try save(ServerSettings(url: try ServerSettings.parseURL(url), token: token))
    } catch {
      problem = error
    }
  }
}
