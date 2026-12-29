import AppKit
import KeyboardShortcuts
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
      let window = FocusKeepingWindow(contentViewController: NSHostingController(rootView: view))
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

/// Gives a text field the keyboard focus back when the user returns to the window.
///
/// The recorder from KeyboardShortcuts clears the window's focus when the window stops being the key
/// window, even if another field has the focus. Without this class, Cmd-V would do nothing after the
/// user has copied the token in another app.
private final class FocusKeepingWindow: NSWindow {
  private var lastFocus: (field: NSTextField, selection: NSRange)?

  override func resignKey() {
    // The field with the focus is the delegate of the text view that edits it. Leave out the
    // recorder, because it starts to record when it gets the focus.
    if let editor = firstResponder as? NSTextView, let field = editor.delegate as? NSTextField,
      !(field is KeyboardShortcuts.RecorderCocoa)
    {
      lastFocus = (field, editor.selectedRange())
    } else {
      lastFocus = nil
    }
    super.resignKey()
  }

  override func becomeKey() {
    super.becomeKey()
    // The recorder clears the focus in a task, which may not have run yet. Restoring the focus in a
    // later task also lets a click on another field go first.
    Task {
      guard let lastFocus, firstResponder === self else { return }
      makeFirstResponder(lastFocus.field)
      lastFocus.field.currentEditor()?.selectedRange = lastFocus.selection
    }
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
      Divider()
      // The recorder stores the shortcut itself, so it takes effect without Save.
      KeyboardShortcuts.Recorder("Open or close Monitor:", name: .togglePopover)
        .accessibilityLabel("Keyboard shortcut to open or close Monitor")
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
