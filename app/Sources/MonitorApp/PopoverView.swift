import AppKit
import MonitorKit
import SwiftUI

struct PopoverView: View {
  let store: MonitorStore
  let detail: ProbeDetail
  let preferences: Preferences
  let notifier: Notifier
  let openSettings: () -> Void
  let openDashboard: (URL) -> Void
  let openNotificationSettings: () -> Void

  var body: some View {
    VStack(alignment: .leading, spacing: 0) {
      if let probe = detail.probe, let settings = store.settings {
        ProbeDetailView(
          probe: probe, detail: detail,
          openInDashboard: { openDashboard(settings.dashboardURL(probeID: probe.id)) })
      } else {
        CountsBar(list: list)
        content
        if let problem = notifier.permission.problem { notificationProblem(problem) }
        footer
      }
    }
    .frame(width: 372)
    .foregroundStyle(Theme.primary)
    .background(Theme.panel)
  }

  private var list: ProbeList? {
    guard case .current(let probes, _) = store.state else { return nil }
    return ProbeList(probes)
  }

  @ViewBuilder private var content: some View {
    switch store.state {
    case .notConfigured(let problem):
      MessageView(title: problem.message) {
        Button("Settings…", action: openSettings)
      }
    case .connecting:
      MessageView(title: "Connecting to \(host)…") {}
    case .unreachable(let error, let lastUpdate):
      MessageView(
        title: error.title(host: host), detail: error.detail,
        note: lastUpdate.map { "Last update: \(updateTime($0, now: .now))" } ?? "No update yet"
      ) {
        if error == .tokenRejected { Button("Settings…", action: openSettings) }
      }
    case .current:
      if let list {
        ScrollsIfTooHigh {
          ProbeListView(
            list: list, detail: detail, preferences: preferences,
            openProbe: { detail.select($0.id) })
        }
      }
    }
  }

  private var host: String { store.settings?.url.host() ?? "the server" }

  private func notificationProblem(_ problem: NotificationPermission.Problem) -> some View {
    MessageView(detail: problem.message) {
      if problem == .off {
        Button("Turn On…", action: openNotificationSettings)
          .accessibilityLabel("Turn on notifications in System Settings")
      }
    }
  }

  private var footer: some View {
    VStack(alignment: .leading, spacing: 8) {
      // Without current statuses, `content` explains why, so don't show an old note too.
      if list != nil { CommandNote(detail: detail) }
      actions
    }
    .padding(.horizontal, Theme.margin)
    .padding(.vertical, 10)
    .background(Theme.bar)
    .overlay(alignment: .top) { Hairline() }
  }

  private var actions: some View {
    HStack(spacing: 8) {
      Button {
        if let url = store.settings?.url { openDashboard(url) }
      } label: {
        HStack(spacing: 7) {
          Image(systemName: "rectangle.3.group")
          Text("Dashboard")
        }
      }
      .disabled(store.settings == nil)
      .accessibilityLabel("Open dashboard")
      Spacer()
      Button {
        Task { await store.refresh() }
      } label: {
        Image(systemName: "arrow.clockwise")
      }
      .disabled(store.settings == nil)
      .help("Refresh")
      .accessibilityLabel("Refresh")
      Menu {
        Button("Settings…", action: openSettings)
          .keyboardShortcut(",")
        Button(notifier.permission.quitTitle) { NSApp.terminate(nil) }
          .keyboardShortcut("q")
          .disabled(!notifier.permission.canQuit)
      } label: {
        Image(systemName: "ellipsis.circle")
      }
      // A menu ignores a custom `PrimitiveButtonStyle` such as `PanelButtonStyle`.
      .buttonStyle(PanelButtonLook())
      .menuIndicator(.hidden)
      .fixedSize()
      .focusRing(cornerRadius: 7)
      .help("Settings and Quit")
      .accessibilityLabel("Settings and Quit menu")
    }
    .buttonStyle(PanelButtonStyle())
    .menuStyle(.button)
  }
}

/// Is as high as its content, up to the limit for the popover.
struct ScrollsIfTooHigh<Content: View>: View {
  @ViewBuilder let content: Content

  var body: some View {
    ViewThatFits(in: .vertical) {
      content
      ScrollView { content }
    }
    .frame(maxHeight: 680)
  }
}

/// Shows the number of alarms, waiting items, ok probes and muted probes, or dashes when there
/// are no current statuses.
private struct CountsBar: View {
  let list: ProbeList?

  var body: some View {
    HStack(spacing: 0) {
      ForEach(ProbeCount.allCases, id: \.self) { count in
        let number = list?.count(count)
        VStack(alignment: .leading, spacing: 1) {
          Text(number.map(String.init) ?? "–")
            .font(.system(size: 26, weight: .semibold, design: .monospaced))
            .foregroundStyle((number ?? 0) == 0 ? Theme.dim : count.color)
          Text(count.title).font(Theme.titleFont).foregroundStyle(Theme.secondary)
        }
        .padding(.horizontal, Theme.margin)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .trailing) {
          if count != ProbeCount.allCases.last { Theme.hairline.frame(width: 1) }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(count.text(number))
      }
    }
    .background(Theme.bar)
  }
}

extension ProbeCount {
  fileprivate var color: Color {
    switch self {
    case .alarms: Theme.critical
    case .waiting: Theme.attention
    case .ok: Theme.primary
    case .muted: Theme.secondary
    }
  }
}

/// Explains a problem, or why there are no current statuses.
private struct MessageView<Actions: View>: View {
  var title: String?
  var detail: String?
  var note: String?
  @ViewBuilder let actions: Actions

  var body: some View {
    VStack(alignment: .leading, spacing: 3) {
      if let title { Text(title).font(.system(size: 16, weight: .semibold)) }
      if let detail { Text(detail).foregroundStyle(Theme.secondary) }
      if let note {
        Text(note)
          .font(.system(size: 12, design: .monospaced))
          .foregroundStyle(Theme.value)
          .padding(.top, 6)
      }
      actions.buttonStyle(PanelButtonStyle()).padding(.top, 6)
    }
    .fixedSize(horizontal: false, vertical: true)
    .frame(maxWidth: .infinity, alignment: .leading)
    .statusBar(Theme.unknown)
    .padding(.horizontal, Theme.margin)
    .padding(.vertical, 16)
    .overlay(alignment: .top) { Hairline() }
  }
}
