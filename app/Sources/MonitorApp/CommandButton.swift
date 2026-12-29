import MonitorKit
import SwiftUI

/// Sends a command, and is disabled until the store has the new status.
struct CommandButton<Content: View>: View {
  let label: String
  /// Names the probe for VoiceOver, in a list where several probes have the same button.
  var probeName: String?
  let command: Command
  let detail: ProbeDetail
  @ViewBuilder let content: Content

  var body: some View {
    Button {
      Task { await detail.perform(command) }
    } label: {
      content
    }
    .disabled(detail.isPerforming(command))
    .help(label)
    .accessibilityLabel([label, probeName].compactMap(\.self).joined(separator: ": "))
  }
}

/// Acknowledges the probe's status, or undoes that. Empty if the user can do neither.
struct AcknowledgeButton<Content: View>: View {
  let probe: Probe
  var probeName: String?
  let detail: ProbeDetail
  @ViewBuilder let content: (_ title: String, _ symbol: String) -> Content

  var body: some View {
    if probe.canAcknowledge, let status = probe.conditionStatus {
      CommandButton(
        label: "Acknowledge \(status.rawValue) status", probeName: probeName,
        command: .acknowledge(probeID: probe.id, status: status), detail: detail
      ) {
        content("Acknowledge", "checkmark")
      }
    } else if probe.canUndoAcknowledgement {
      CommandButton(
        label: "Undo acknowledgement", probeName: probeName,
        command: .undoAcknowledgement(probeID: probe.id), detail: detail
      ) {
        content("Undo", "arrow.uturn.backward")
      }
    }
  }
}

/// Shows the problem with the last command, if there was one.
struct CommandNote: View {
  let detail: ProbeDetail

  var body: some View {
    if let note = detail.note {
      Text(note).font(.system(size: 12)).foregroundStyle(Theme.secondary).lineLimit(1).help(note)
    }
  }
}
