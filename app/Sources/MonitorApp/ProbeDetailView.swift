import MonitorKit
import SwiftUI

struct ProbeDetailView: View {
  let probe: Probe
  let detail: ProbeDetail
  let preferences: Preferences
  let openInDashboard: () -> Void

  /// The history is out of date when either value changes.
  private struct HistoryID: Equatable {
    let probeID: Int
    let lastExecutedAt: Date?
  }

  var body: some View {
    header
    ScrollsIfTooHigh {
      VStack(alignment: .leading, spacing: 0) {
        incidents
        message
        history
      }
    }
    .task(id: HistoryID(probeID: probe.id, lastExecutedAt: probe.lastExecutedAt)) {
      await detail.loadHistory()
    }
    Divider()
    VStack(alignment: .leading, spacing: 6) {
      if let note = detail.note {
        Text(note).font(.callout).foregroundStyle(Theme.secondary).lineLimit(1).help(note)
      }
      actions
    }
    .padding(.horizontal, 12)
    .padding(.vertical, 8)
  }

  private func section(@ViewBuilder _ content: () -> some View) -> some View {
    VStack(alignment: .leading, spacing: 4, content: content)
      .fixedSize(horizontal: false, vertical: true)
      .frame(maxWidth: .infinity, alignment: .leading)
      .padding(.horizontal, 12)
      .padding(.vertical, 8)
  }

  private var header: some View {
    section {
      HStack {
        Button {
          detail.select(nil)
        } label: {
          HStack(spacing: 4) {
            Image(systemName: "chevron.left")
            Text("Probes")
          }
        }
        .accessibilityLabel("Back to Probes")
        Spacer()
        pinButton
      }
      .buttonStyle(.borderless)
      HStack(alignment: .firstTextBaseline, spacing: 8) {
        ProbeSymbol(probe: probe).accessibilityHidden(true)
        VStack(alignment: .leading, spacing: 2) {
          Text(probe.nameWithWatcher).font(.headline)
          Text(probe.stateLine(now: .now)).foregroundStyle(Theme.secondary)
        }
      }
    }
  }

  private var pinButton: some View {
    let isPinned = preferences.pinned.contains(probe.id)
    return Button {
      preferences.setPinned(!isPinned, probe: probe)
    } label: {
      Image(systemName: isPinned ? "pin.fill" : "pin")
    }
    .help(isPinned ? "Unpin" : "Show above the other ok probes")
    .accessibilityLabel("Pin")
    .accessibilityValue(isPinned ? "on" : "off")
  }

  @ViewBuilder private var incidents: some View {
    if let incidents = probe.incidents, !incidents.isEmpty {
      Divider()
      section { ForEach(incidents, id: \.id, content: incidentRow) }
    }
  }

  private func incidentRow(_ incident: Incident) -> some View {
    VStack(alignment: .trailing, spacing: 4) {
      HStack(alignment: .firstTextBaseline, spacing: 8) {
        Text("!").bold().foregroundStyle(Theme.critical).accessibilityHidden(true)
        Text(incident.summary).textSelection(.enabled)
        if let url = incident.webURL {
          Link(destination: url) { Image(systemName: "arrow.up.right") }
            .accessibilityLabel("Open \(incident.summary)")
        }
        Spacer(minLength: 0)
      }
      CommandButton(
        title: "Acknowledge", label: "Acknowledge \(incident.summary)",
        command: .acknowledgeIncident(id: incident.id), detail: detail)
    }
  }

  @ViewBuilder private var message: some View {
    let text = probe.messageText
    if !text.characters.isEmpty {
      Divider()
      section { Text(text).textSelection(.enabled) }
    }
  }

  @ViewBuilder private var history: some View {
    switch detail.history {
    case .loading, .loaded([]):
      EmptyView()
    case .loaded(let runs):
      Divider()
      section {
        Text("History").font(.headline)
        Grid(alignment: .leading, horizontalSpacing: 8, verticalSpacing: 2) {
          ForEach(Array(runs.enumerated()), id: \.offset) { _, run in
            GridRow {
              Image(systemName: "circle.fill")
                .foregroundStyle(run.status.color)
                .accessibilityHidden(true)
              Text(run.status.rawValue)
              Text(run.startText(now: .now)).foregroundStyle(Theme.secondary)
            }
            .accessibilityElement(children: .combine)
          }
        }
      }
    case .failed(let problem):
      Divider()
      section { Text(problem).foregroundStyle(Theme.secondary) }
    }
  }

  private var actions: some View {
    HStack {
      if probe.canAcknowledge, let status = probe.conditionStatus {
        CommandButton(
          title: "Acknowledge", label: "Acknowledge \(status.rawValue) status",
          command: .acknowledge(probeID: probe.id, status: status), detail: detail)
      } else if probe.canUndoAcknowledgement {
        CommandButton(
          title: "Undo", label: "Undo acknowledgement",
          command: .undoAcknowledgement(probeID: probe.id), detail: detail)
      }
      let isRunning = detail.isPerforming(.run(probeID: probe.id))
      Button {
        Task { await detail.run(probe) }
      } label: {
        Text("Run now")
          .opacity(isRunning ? 0 : 1)
          .overlay { if isRunning { ProgressView().controlSize(.mini) } }
      }
      .disabled(!probe.enabled || isRunning)
      .accessibilityLabel("Run now")
      .accessibilityValue(isRunning ? "running" : "")
      Spacer()
      Button(action: openInDashboard) {
        HStack(spacing: 4) {
          Text("Open in dashboard")
          Image(systemName: "arrow.up.right")
        }
      }
      .buttonStyle(.borderless)
      .accessibilityLabel("Open in dashboard")
    }
  }
}

/// Sends a command, and is disabled until the store has the new status.
private struct CommandButton: View {
  let title: String
  let label: String
  let command: Command
  let detail: ProbeDetail

  var body: some View {
    Button(title) { Task { await detail.perform(command) } }
      .disabled(detail.isPerforming(command))
      .help(label)
      .accessibilityLabel(label)
  }
}
