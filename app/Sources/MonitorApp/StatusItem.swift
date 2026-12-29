import AppKit
import KeyboardShortcuts
import MonitorKit
import Observation
import SwiftUI

extension KeyboardShortcuts.Name {
  /// The name is part of the UserDefaults key, so changing it would lose the user's shortcut.
  static let togglePopover = Self("togglePopover")
}

/// The menu bar item and its popover.
@MainActor final class StatusItem: NSObject {
  private let store: MonitorStore
  private let detail: ProbeDetail
  private let preferences: Preferences
  private let notifier: Notifier
  private let openSettings: () -> Void
  private let popover = NSPopover()
  /// `popover.isShown` stays true until the closing animation ends, so it can't tell a closing
  /// popover from an open one. This stays true after the popover has closed, until `showPopover`.
  private var isClosing = false
  /// Whether `show` was called while the popover was closing. The popover then opens only after the
  /// closing animation.
  private var isShowDelayed = false
  private var isMenuOpen = false
  private var item: NSStatusItem?
  private var updates: Task<Void, Never>?

  init(
    store: MonitorStore, detail: ProbeDetail, preferences: Preferences,
    notifier: Notifier, openSettings: @escaping () -> Void
  ) {
    self.store = store
    self.detail = detail
    self.preferences = preferences
    self.notifier = notifier
    self.openSettings = openSettings
  }

  func install() {
    let item = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
    item.button?.target = self
    item.button?.action = #selector(togglePopover)
    item.button?.imagePosition = .imageLeading
    self.item = item
    popover.delegate = self
    popover.behavior = .transient
    // Extends the view's background into the arrow, which is glass otherwise.
    popover.hasFullSizeContent = true
    // macOS closes a transient popover on a click in another app, but stops doing so once a menu in
    // the popover has been opened, until the popover is shown again. So close it here too. This
    // handler doesn't get clicks in our own app, so a click in the popover doesn't close it. The
    // handler is never removed, because the popover is needed as long as the app runs.
    _ = NSEvent.addGlobalMonitorForEvents(matching: [.leftMouseDown, .rightMouseDown]) {
      [weak self] _ in
      guard let self, popover.isShown else { return }
      popover.performClose(nil)
    }
    // Esc goes from a probe's details back to the list. A keyboard shortcut on the back button
    // isn't enough. After a click on selectable text, that text has the keyboard focus, and Esc
    // closes the popover without triggering the shortcut. This handler is never removed either.
    _ = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { [weak self] event in
      guard let self, event.charactersIgnoringModifiers == String(KeyEquivalent.escape.character),
        event.window == popover.contentViewController?.view.window, detail.probe != nil
      else { return event }
      detail.select(nil)
      return nil
    }
    // A focused SwiftUI button reacts to Space, but not to Return or Enter. So send the popover a
    // Space instead of either key. Holding the key down must not press the button repeatedly.
    _ = NSEvent.addLocalMonitorForEvents(matching: [.keyDown, .keyUp]) { [weak self] event in
      guard let self, ["\r", "\u{3}"].contains(event.charactersIgnoringModifiers),
        event.window == popover.contentViewController?.view.window
      else { return event }
      if event.type == .keyDown, event.isARepeat { return nil }
      return NSEvent.keyEvent(
        with: event.type, location: event.locationInWindow, modifierFlags: event.modifierFlags,
        timestamp: event.timestamp, windowNumber: event.windowNumber, context: nil,
        characters: " ", charactersIgnoringModifiers: " ", isARepeat: false, keyCode: 49)
    }
    KeyboardShortcuts.onKeyDown(for: .togglePopover) { [weak self] in
      guard let self else { return }
      // While a menu is open, KeyboardShortcuts can call this several times for one key press. A
      // closing popover counts as open then, so that the repeated calls don't open it again.
      toggle(isOpen: popover.isShown && (!isClosing || isMenuOpen))
    }
    NotificationCenter.default.addObserver(
      self, selector: #selector(menuDidOpen), name: NSMenu.didBeginTrackingNotification, object: nil
    )
    NotificationCenter.default.addObserver(
      self, selector: #selector(menuDidClose), name: NSMenu.didEndTrackingNotification, object: nil)

    updates = Task { [weak self, store] in
      for await _ in Observations({ store.state }) { self?.update() }
    }
    // After midnight, the time of the last update needs its date.
    NotificationCenter.default.addObserver(
      self, selector: #selector(dayChanged), name: .NSCalendarDayChanged, object: nil)
  }

  // The system can post this notification on a background thread.
  @objc nonisolated private func dayChanged() {
    Task { @MainActor in update() }
  }

  @objc private func menuDidOpen() {
    isMenuOpen = true
  }

  @objc private func menuDidClose() {
    isMenuOpen = false
  }

  private func update() {
    guard let button = item?.button else { return }
    let title = MenuBarTitle(state: store.state)
    button.image = title.image
    button.attributedTitle = title.text
    button.appearsDisabled = title.isDimmed
    let label = store.state.accessibilityLabel { updateTime($0, now: .now) }
    button.setAccessibilityLabel(label)
    button.toolTip = label
  }

  /// Called on a click on the menu bar item. A closing popover counts as open, in case the same click
  /// has already started to close it. Otherwise the click would open it again.
  @objc private func togglePopover() {
    toggle(isOpen: popover.isShown)
  }

  private func toggle(isOpen: Bool) {
    if isOpen {
      popover.performClose(nil)
    } else {
      showPopover(probeID: nil)
    }
  }

  /// Shows the list, or leaves an open popover as it is.
  func showListUnlessShown() {
    if !popover.isShown || isClosing { showPopover(probeID: nil) }
  }

  /// Shows the probe's details, or the list if the id is nil.
  func showPopover(probeID: Int?) {
    guard let button = item?.button else { return }
    detail.select(probeID)
    // The last poll can be several seconds old.
    Task { await store.refresh() }
    Task { await notifier.readPermission() }
    // A new view starts at the top of the list.
    let content = NSHostingController(
      rootView: PopoverView(
        store: store, detail: detail, preferences: preferences, notifier: notifier,
        openSettings: { [weak self] in
          self?.popover.performClose(nil)
          self?.openSettings()
        },
        openDashboard: { [weak self] url in
          self?.popover.performClose(nil)
          NSWorkspace.shared.open(url)
        },
        openNotificationSettings: { [weak self] in
          self?.popover.performClose(nil)
          self?.notifier.openSystemSettings()
        }))
    content.sizingOptions = .preferredContentSize
    popover.contentViewController = content
    // Only an active app's popover gets key presses.
    NSApp.activate()
    if popover.isShown && isClosing { isShowDelayed = true }
    isClosing = false
    // Call this even if `isShown` is true. A click on a notification can close an open popover, and
    // `isShown` stays true until the popover has closed.
    popover.show(relativeTo: button.bounds, of: button, preferredEdge: .minY)
    makePopoverKey()
  }

  private func makePopoverKey() {
    let window = popover.contentViewController?.view.window
    window?.makeKey()
    // With "Keyboard navigation" on in System Settings, `show` focuses the first control.
    window?.makeFirstResponder(nil)
  }
}

extension StatusItem: NSPopoverDelegate {
  func popoverWillClose(_ notification: Notification) {
    isClosing = true
  }

  func popoverWillShow(_ notification: Notification) {
    guard isShowDelayed else { return }
    isShowDelayed = false
    // `showPopover` has already called `makePopoverKey`, but that was before the popover opened. So
    // call it again. `popoverDidShow` would be too late. It comes after the opening animation, and
    // the user may have pressed Tab by then, so `makePopoverKey` would take the focus away again.
    //
    // With "Keyboard navigation" on, the popover focuses its first control after this method
    // returns, so wait for that.
    Task { makePopoverKey() }
  }
}
