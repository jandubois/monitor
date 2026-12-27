import MonitorKit
import SwiftUI

struct ProbeListView: View {
  let list: ProbeList
  let preferences: Preferences
  let openProbe: (Probe) -> Void

  var body: some View {
    VStack(alignment: .leading, spacing: 0) {
      section("Alarms", list.alarms) { probe in
        ReasonRow(
          probe: probe, label: "Alarm, \(statusName(probe)): \(name(probe, with: probe.reason))",
          open: openProbe)
      }
      section("Waiting for you", list.attention) { probe in
        ReasonRow(
          probe: probe, label: "Waiting: \(name(probe, with: probe.reason))", open: openProbe)
      }
      section("Acknowledged", list.acknowledged) { probe in
        ReasonRow(
          probe: probe,
          label: "Acknowledged, \(statusName(probe)): \(name(probe, with: probe.reason))",
          open: openProbe)
      }
      section("Pinned", list.pinned) { okRow($0, prefix: "Pinned, ok") }
      if let title = list.okTitle {
        ListSection {
          okHeader(title)
        } rows: {
          if !preferences.isOKFolded {
            ForEach(list.ok) { okRow($0, prefix: "OK") }
            ForEach(list.inactive) { inactive in
              let probe = inactive.probe
              ValueRow(
                probe: probe, color: Theme.unknown, value: inactive.reason.label,
                label: "\(probe.nameWithWatcher), \(inactive.reason.label)", open: openProbe)
            }
          }
        }
      }
    }
  }

  @ViewBuilder private func section(
    _ title: String, _ probes: [Probe], @ViewBuilder row: @escaping (Probe) -> some View
  ) -> some View {
    if !probes.isEmpty {
      ListSection {
        Text(title).accessibilityAddTraits(.isHeader)
      } rows: {
        ForEach(probes, content: row)
      }
    }
  }

  private func okHeader(_ title: String) -> some View {
    Button {
      preferences.isOKFolded.toggle()
    } label: {
      HStack(spacing: 4) {
        Text(title)
        Image(systemName: preferences.isOKFolded ? "chevron.right" : "chevron.down")
          .imageScale(.small)
        Spacer(minLength: 0)
      }
      .contentShape(.rect)
    }
    .buttonStyle(.plain)
    .accessibilityLabel(title)
    .accessibilityValue(preferences.isOKFolded ? "collapsed" : "expanded")
  }

  private func okRow(_ probe: Probe, prefix: String) -> some View {
    ValueRow(
      probe: probe, color: Theme.ok, value: probe.summary,
      label: "\(prefix): \(name(probe, with: probe.summary))", open: openProbe)
  }

  private func name(_ probe: Probe, with text: String?) -> String {
    [probe.nameWithWatcher, text].compactMap(\.self).joined(separator: ": ")
  }

  private func statusName(_ probe: Probe) -> String { (probe.status ?? .unknown).rawValue }
}

private struct ListSection<Header: View, Rows: View>: View {
  @ViewBuilder let header: Header
  @ViewBuilder let rows: Rows

  var body: some View {
    VStack(alignment: .leading, spacing: 0) {
      header
        .font(Theme.titleFont)
        .foregroundStyle(Theme.secondary)
        .padding(.horizontal, Theme.margin)
        .padding(.bottom, 3)
      rows
    }
    .padding(.top, 9)
    .padding(.bottom, 6)
    .frame(maxWidth: .infinity, alignment: .leading)
    .overlay(alignment: .top) { Hairline() }
  }
}

/// Shows a probe with the reason for its status, its recent runs and the age of its last result.
private struct ReasonRow: View {
  let probe: Probe
  /// Names the row for VoiceOver, without its age.
  let label: String
  let open: (Probe) -> Void

  var body: some View {
    let age = probe.lastExecutedAt.map { shortAge(of: $0, now: .now) }
    RowButton(probe: probe, open: open) {
      HStack(spacing: 11) {
        VStack(alignment: .leading, spacing: 3) {
          Text(probe.nameWithWatcher).fontWeight(.semibold)
          if let reason = probe.reason {
            Text(reason).font(.system(size: 12)).foregroundStyle(Theme.secondary)
          }
        }
        .lineLimit(1)
        .frame(maxWidth: .infinity, alignment: .leading)
        VStack(alignment: .trailing, spacing: 4) {
          if !probe.statusStrip.isEmpty { StatusStrip(statuses: probe.statusStrip) }
          if let age {
            Text(age).font(.system(size: 11, design: .monospaced)).foregroundStyle(Theme.secondary)
          }
        }
        .fixedSize()
      }
      .statusBar((probe.status ?? .unknown).color, isOutlined: probe.isAcknowledged)
      .padding(.vertical, 8)
    }
    .accessibilityLabel(label)
    .accessibilityValue(age.map { "\($0) ago" } ?? "")
  }
}

/// Shows a probe on one line, with its summary or the reason why it is inactive.
private struct ValueRow: View {
  let probe: Probe
  let color: Color
  let value: String?
  /// Names the row for VoiceOver.
  let label: String
  let open: (Probe) -> Void

  var body: some View {
    RowButton(probe: probe, open: open) {
      HStack(spacing: 11) {
        Text(probe.nameWithWatcher).layoutPriority(1)
        if let value {
          Text(value)
            .font(.system(size: 12, design: .monospaced))
            .foregroundStyle(Theme.value)
            // Leaves room for a short value next to a long name.
            .frame(minWidth: 44, maxWidth: .infinity, alignment: .trailing)
        }
      }
      .lineLimit(1)
      .frame(maxWidth: .infinity, alignment: .leading)
      .statusBar(color, height: 12)
      .padding(.vertical, 5)
    }
    .accessibilityLabel(label)
  }
}

private struct RowButton<Content: View>: View {
  let probe: Probe
  let open: (Probe) -> Void
  @ViewBuilder let content: Content
  @State private var isHovered = false

  var body: some View {
    Button {
      open(probe)
    } label: {
      content
        .padding(.horizontal, Theme.margin)
        .background { if isHovered { Theme.button } }
        .contentShape(.rect)
    }
    .buttonStyle(.plain)
    .onHover { isHovered = $0 }
    .help(probe.tooltip)
  }
}

private struct StatusStrip: View {
  /// Oldest first.
  let statuses: [ProbeStatus]

  var body: some View {
    HStack(spacing: 2) {
      ForEach(Array(statuses.enumerated()), id: \.offset) { _, status in
        RoundedRectangle(cornerRadius: 1).fill(status.color).frame(width: 4, height: 14)
      }
    }
    .accessibilityHidden(true)
  }
}
