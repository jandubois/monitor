import MonitorKit
import SwiftUI

struct ProbeListView: View {
  let list: ProbeList
  let preferences: Preferences
  @Binding var showsMore: Bool

  var body: some View {
    VStack(alignment: .leading, spacing: 0) {
      if list.alarms.isEmpty && list.attention.isEmpty {
        section { Text("No alarms").padding(.vertical, 3) }
      }
      if !list.alarms.isEmpty {
        section { ForEach(list.alarms, content: alarmRow) }
      }
      if !list.attention.isEmpty {
        if !list.alarms.isEmpty { Divider() }
        section { ForEach(list.attention, content: attentionRow) }
      }
      if !list.acknowledged.isEmpty || !list.pinned.isEmpty || list.moreLabel != nil {
        Divider()
        section {
          ForEach(list.acknowledged, content: acknowledgedRow)
          ForEach(list.pinned) { okRow($0, isPinned: true) }
          if let label = list.moreLabel { more(label) }
        }
      }
    }
    .frame(maxWidth: .infinity, alignment: .leading)
  }

  private func section(@ViewBuilder _ rows: () -> some View) -> some View {
    VStack(alignment: .leading, spacing: 0, content: rows)
      .padding(.horizontal, 12)
      .padding(.vertical, 6)
  }

  @ViewBuilder private func more(_ label: String) -> some View {
    Button {
      showsMore.toggle()
    } label: {
      HStack(spacing: 8) {
        Image(systemName: showsMore ? "chevron.down" : "chevron.right")
          .frame(width: ProbeRow.symbolWidth)
        Text(label)
        Spacer(minLength: 0)
      }
      .padding(.vertical, 3)
      .contentShape(.rect)
    }
    .buttonStyle(.plain)
    .foregroundStyle(.secondary)
    .accessibilityLabel(label)
    .accessibilityValue(showsMore ? "expanded" : "collapsed")
    if showsMore {
      ForEach(list.ok) { okRow($0, isPinned: false) }
      ForEach(list.inactive) { inactive in
        ProbeRow(
          symbol: "circle.dotted", color: .gray, text: inactive.probe.name,
          tag: inactive.reason.label, tooltip: inactive.probe.summary,
          label: "\(inactive.probe.name), \(inactive.reason.label)")
      }
    }
  }

  private func alarmRow(_ probe: Probe) -> some View {
    let status = probe.status ?? .unknown
    return ProbeRow(
      symbol: "circle.fill", color: status.color, text: probe.nameWithWatcher, age: probe.age,
      tooltip: probe.summary, label: "Alarm, \(status.rawValue): \(probe.nameWithWatcher)")
  }

  private func attentionRow(_ probe: Probe) -> some View {
    let text = probe.summary ?? probe.name
    return ProbeRow(
      symbol: "diamond.fill", color: ProbeStatus.attention.color, text: text,
      tooltip: probe.summary, label: "Waiting: \(text)")
  }

  private func acknowledgedRow(_ probe: Probe) -> some View {
    let status = probe.status ?? .unknown
    return ProbeRow(
      symbol: "circle", color: status.color, text: probe.nameWithWatcher, tag: "acknowledged",
      age: probe.age, tooltip: probe.summary,
      label: "Acknowledged, \(status.rawValue): \(probe.nameWithWatcher)")
  }

  private func okRow(_ probe: Probe, isPinned: Bool) -> some View {
    let text = probe.summary.map { "\(probe.name): \($0)" } ?? probe.name
    return ProbeRow(
      symbol: "checkmark", color: ProbeStatus.ok.color, text: text, tooltip: probe.summary,
      label: "\(isPinned ? "Pinned, ok" : "OK"): \(text)"
    )
    .contextMenu {
      Button(isPinned ? "Unpin" : "Pin") {
        preferences.setPinned(!isPinned, probe: probe)
      }
    }
  }
}

private struct ProbeRow: View {
  static let symbolWidth: CGFloat = 14

  let symbol: String
  let color: Color
  let text: String
  var tag: String?
  var age: String?
  let tooltip: String?
  /// Names the row for VoiceOver, without its age.
  let label: String

  var body: some View {
    HStack(spacing: 8) {
      Image(systemName: symbol)
        .foregroundStyle(color)
        .frame(width: Self.symbolWidth)
      Text(text).lineLimit(1)
      Spacer(minLength: 0)
      if let tag { Text(tag).font(.callout).foregroundStyle(.secondary).fixedSize() }
      if let age { Text(age).monospacedDigit().foregroundStyle(.secondary).fixedSize() }
    }
    .padding(.vertical, 3)
    .contentShape(.rect)
    .help(tooltip ?? "")
    .accessibilityElement(children: .ignore)
    .accessibilityLabel(label)
    .accessibilityValue(age.map { "\($0) ago" } ?? "")
  }
}

extension Probe {
  fileprivate var age: String? { lastExecutedAt.map { shortAge(of: $0, now: .now) } }
}

extension ProbeStatus {
  fileprivate var color: Color {
    switch self {
    case .critical: .red
    case .warning: .yellow
    case .attention: .blue
    case .ok: .green
    case .unknown: .gray
    }
  }
}
