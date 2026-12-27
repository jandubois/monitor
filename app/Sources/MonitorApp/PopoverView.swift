import AppKit
import MonitorKit
import SwiftUI

struct PopoverView: View {
  let store: MonitorStore
  let detail: ProbeDetail
  let preferences: Preferences
  let openSettings: () -> Void
  let openDashboard: (URL) -> Void
  @State private var showsMore = false

  var body: some View {
    VStack(alignment: .leading, spacing: 0) {
      if let probe = detail.probe, let settings = store.settings {
        ProbeDetailView(
          probe: probe, detail: detail, preferences: preferences,
          openInDashboard: { openDashboard(settings.dashboardURL(probeID: probe.id)) })
      } else {
        content
        Divider()
        footer
      }
    }
    .frame(width: 360)
    // The popover's glass takes on the color of the window behind it, and the status colors
    // are hard to see on a medium gray.
    .background(Color(nsColor: .windowBackgroundColor).opacity(0.85))
  }

  @ViewBuilder private var content: some View {
    switch store.state {
    case .notConfigured(let problem):
      MessageView(title: problem.message) {
        Button("Settings…", action: openSettings)
      }
    case .connecting:
      MessageView(title: "Connecting to \(host)…")
    case .unreachable(let error, let lastUpdate):
      MessageView(
        title: error.title(host: host), detail: error.detail,
        note: lastUpdate.map { "Last update: \(updateTime($0, now: .now))" } ?? "No update yet"
      ) {
        if error == .tokenRejected { Button("Settings…", action: openSettings) }
      }
    case .current(let probes, _):
      let list = ProbeList(probes, pinned: preferences.pinned)
      ScrollsIfTooHigh {
        ProbeListView(
          list: list, openProbe: { detail.select($0.id) }, showsMore: $showsMore)
      }
    }
  }

  private var host: String { store.settings?.url.host() ?? "the server" }

  private var footer: some View {
    HStack {
      Button("Open dashboard") {
        if let url = store.settings?.url { openDashboard(url) }
      }
      .disabled(store.settings == nil)
      Spacer()
      Button("Refresh") { Task { await store.refresh() } }
        .disabled(store.settings == nil)
      Spacer()
      Menu {
        Button("Settings…", action: openSettings)
        Button("Quit Monitor") { NSApp.terminate(nil) }
      } label: {
        Image(systemName: "gearshape")
      }
      .menuIndicator(.hidden)
      .fixedSize()
      .accessibilityLabel("Settings and Quit menu")
    }
    .buttonStyle(.borderless)
    .menuStyle(.button)
    .padding(.horizontal, 12)
    .padding(.vertical, 8)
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
    .frame(maxHeight: 560)
  }
}

/// Stands in for the list when there are no current statuses.
private struct MessageView<Actions: View>: View {
  let title: String
  var detail: String?
  var note: String?
  @ViewBuilder let actions: Actions

  var body: some View {
    VStack(alignment: .leading, spacing: 6) {
      Text(title).font(.headline)
      if let detail { Text(detail) }
      if let note { Text(note).foregroundStyle(.secondary) }
      actions
    }
    .fixedSize(horizontal: false, vertical: true)
    .frame(maxWidth: .infinity, alignment: .leading)
    .padding(12)
  }
}

extension MessageView where Actions == EmptyView {
  init(title: String) {
    self.init(title: title) { EmptyView() }
  }
}
