import MonitorKit
import SwiftUI

struct ProbeListView: View {
  let list: ProbeList
  let detail: ProbeDetail
  let preferences: Preferences
  let openProbe: (Probe) -> Void

  var body: some View {
    VStack(alignment: .leading, spacing: 0) {
      section("Alarms", list.alarms) { probe in
        ReasonRow(
          probe: probe, label: "Alarm, \(statusName(probe)): \(name(probe, with: probe.reason))",
          detail: detail, open: openProbe)
      }
      section("Waiting for you", list.attention) { probe in
        ReasonRow(
          probe: probe, label: "Waiting: \(name(probe, with: probe.reason))",
          detail: detail, open: openProbe)
      }
      section("Acknowledged", list.acknowledged) { probe in
        ReasonRow(
          probe: probe,
          label: "Acknowledged, \(statusName(probe)): \(name(probe, with: probe.reason))",
          detail: detail, open: openProbe)
      }
      if let title = list.okTitle {
        PanelSection {
          okHeader(title)
        } rows: {
          if !preferences.isOKFolded {
            ForEach(list.ok, content: okRow)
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
      PanelSection {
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
      .padding(.horizontal, 8)
      .padding(.vertical, 2)
      .contentShape(.rect)
    }
    .buttonStyle(.plain)
    .focusRing()
    // Keeps the title aligned with the other sections' titles.
    .padding(.horizontal, -8)
    .padding(.vertical, -2)
    .accessibilityLabel(title)
    .accessibilityValue(preferences.isOKFolded ? "collapsed" : "expanded")
  }

  private func okRow(_ probe: Probe) -> some View {
    ValueRow(
      probe: probe, color: Theme.ok, value: probe.summary,
      label: "OK: \(name(probe, with: probe.summary))", open: openProbe)
  }

  private func name(_ probe: Probe, with text: String?) -> String {
    [probe.nameWithWatcher, text].compactMap(\.self).joined(separator: ": ")
  }

  private func statusName(_ probe: Probe) -> String { (probe.status ?? .unknown).rawValue }
}

/// Shows a probe with the reason for its status, its recent runs and the age of its last result.
private struct ReasonRow: View {
  let probe: Probe
  /// Names the row for VoiceOver, without its age.
  let label: String
  let detail: ProbeDetail
  let open: (Probe) -> Void
  @State private var isHovered = false

  var body: some View {
    let hasButton = probe.canAcknowledge || probe.canUndoAcknowledgement
    let age = probe.lastExecutedAt.map { shortAge(of: $0, now: .now) }
    RowButton(probe: probe, isHighlighted: isHovered, open: open) {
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
      .statusBar(probe.color, isOutlined: probe.isAcknowledged)
      .padding(.vertical, 8)
      // Leaves room for the button, which is 32 points wide.
      .padding(.trailing, hasButton ? 32 + 11 : 0)
    }
    .accessibilityLabel(label)
    .accessibilityValue(age.map { "\($0) ago" } ?? "")
    // The button isn't part of the row's button, so a click on it doesn't open the details.
    .overlay(alignment: .trailing) {
      AcknowledgeButton(probe: probe, probeName: probe.nameWithWatcher, detail: detail) {
        _, symbol in
        Image(systemName: symbol)
      }
      .buttonStyle(PanelButtonStyle(isOnHighlight: isHovered))
      .padding(.trailing, Theme.margin)
    }
    .onHover { isHovered = $0 }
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
  @State private var isHovered = false

  var body: some View {
    RowButton(probe: probe, isHighlighted: isHovered, open: open) {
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
    .onHover { isHovered = $0 }
  }
}

private struct RowButton<Content: View>: View {
  let probe: Probe
  let isHighlighted: Bool
  let open: (Probe) -> Void
  @ViewBuilder let content: Content

  var body: some View {
    Button {
      open(probe)
    } label: {
      content
        .padding(.horizontal, Theme.margin)
        .background { if isHighlighted { Theme.button } }
        .contentShape(.rect)
    }
    .buttonStyle(.plain)
    .focusRing()
    .help(probe.tooltip)
  }
}
