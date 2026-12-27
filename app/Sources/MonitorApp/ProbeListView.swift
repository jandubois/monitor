import MonitorKit
import SwiftUI

struct ProbeListView: View {
  let list: ProbeList
  let openProbe: (Probe) -> Void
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
        let probe = inactive.probe
        ProbeRow(
          probe: probe, text: probe.name, tag: inactive.reason.label,
          label: "\(probe.name), \(inactive.reason.label)", open: openProbe)
      }
    }
  }

  private func alarmRow(_ probe: Probe) -> some View {
    let status = probe.status ?? .unknown
    return ProbeRow(
      probe: probe, text: probe.nameWithWatcher, age: probe.age,
      label: "Alarm, \(status.rawValue): \(probe.nameWithWatcher)", open: openProbe)
  }

  private func attentionRow(_ probe: Probe) -> some View {
    let text = probe.summary ?? probe.name
    return ProbeRow(probe: probe, text: text, label: "Waiting: \(text)", open: openProbe)
  }

  private func acknowledgedRow(_ probe: Probe) -> some View {
    let status = probe.status ?? .unknown
    return ProbeRow(
      probe: probe, text: probe.nameWithWatcher, tag: "acknowledged", age: probe.age,
      label: "Acknowledged, \(status.rawValue): \(probe.nameWithWatcher)", open: openProbe)
  }

  private func okRow(_ probe: Probe, isPinned: Bool) -> some View {
    let text = probe.summary.map { "\(probe.name): \($0)" } ?? probe.name
    return ProbeRow(
      probe: probe, text: text, label: "\(isPinned ? "Pinned, ok" : "OK"): \(text)",
      open: openProbe)
  }
}

private struct ProbeRow: View {
  static let symbolWidth: CGFloat = 14

  let probe: Probe
  let text: String
  var tag: String?
  var age: String?
  /// Names the row for VoiceOver, without its age.
  let label: String
  let open: (Probe) -> Void
  @State private var isHovered = false

  var body: some View {
    Button {
      open(probe)
    } label: {
      HStack(spacing: 8) {
        ProbeSymbol(probe: probe).frame(width: Self.symbolWidth)
        Text(text).lineLimit(1)
        Spacer(minLength: 0)
        if let tag { Text(tag).font(.callout).foregroundStyle(.secondary).fixedSize() }
        if let age { Text(age).monospacedDigit().foregroundStyle(.secondary).fixedSize() }
        Image(systemName: "chevron.right")
          .font(.caption2.weight(.semibold))
          .foregroundStyle(.tertiary)
      }
      .padding(.vertical, 3)
      .background {
        if isHovered {
          RoundedRectangle(cornerRadius: 5).fill(.quaternary).padding(.horizontal, -6)
        }
      }
      .contentShape(.rect)
    }
    .buttonStyle(.plain)
    .onHover { isHovered = $0 }
    .help(probe.tooltip)
    .accessibilityLabel(label)
    .accessibilityValue(age.map { "\($0) ago" } ?? "")
  }
}

extension Probe {
  fileprivate var age: String? { lastExecutedAt.map { shortAge(of: $0, now: .now) } }
}
