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
    let results = loadedResults
    let runs = StatusRun.latest(in: results, now: .now)
    bar
    header(latestRun: runs.first)
    ScrollsIfTooHigh {
      VStack(alignment: .leading, spacing: 0) {
        incidents
        if let disk = DiskSpace(results: results, arguments: probe.arguments) {
          DiskGauge(disk: disk, color: probe.color)
          if let dates = disk.trendDates { trend(disk, dates) }
        }
        recentRuns(results)
        message
        history(runs)
      }
    }
    .task(id: HistoryID(probeID: probe.id, lastExecutedAt: probe.lastExecutedAt)) {
      await detail.loadHistory()
    }
    footer
  }

  /// The probe's last results, newest first. Empty until they have loaded.
  private var loadedResults: [ProbeResult] {
    if case .loaded(let results) = detail.history { results } else { [] }
  }

  private var bar: some View {
    HStack {
      Button {
        detail.select(nil)
      } label: {
        HStack(spacing: 5) {
          Image(systemName: "chevron.left")
          Text("Probes")
        }
        .padding(.horizontal, 5)
        .padding(.vertical, 3)
        .contentShape(.rect)
      }
      .accessibilityLabel("Back to Probes")
      Spacer()
      pinButton
    }
    .buttonStyle(.plain)
    .foregroundStyle(Theme.secondary)
    .padding(.horizontal, 10)
    .padding(.vertical, 9)
    .background(Theme.bar)
  }

  private var pinButton: some View {
    let isPinned = preferences.pinned.contains(probe.id)
    return Button {
      preferences.setPinned(!isPinned, probe: probe)
    } label: {
      Image(systemName: isPinned ? "pin.fill" : "pin")
        .foregroundStyle(isPinned ? Theme.primary : Theme.secondary)
        .padding(4)
        .contentShape(.rect)
    }
    .help(isPinned ? "Unpin" : "Show above the other ok probes")
    .accessibilityLabel("Pin")
    .accessibilityValue(isPinned ? "on" : "off")
  }

  private func header(latestRun: StatusRun?) -> some View {
    let title = Text(probe.stateTitle).fontWeight(.semibold).foregroundStyle(probe.color)
    let suffix = probe.stateSuffix(latestRun: latestRun, now: .now) { updateTime($0, now: .now) }
    return VStack(alignment: .leading, spacing: 1) {
      Text(probe.nameWithWatcher).font(.system(size: 16, weight: .semibold))
      Text("\(title)\(suffix)").foregroundStyle(Theme.secondary)
    }
    .fixedSize(horizontal: false, vertical: true)
    .frame(maxWidth: .infinity, alignment: .leading)
    .statusBar(probe.color, isOutlined: probe.isAcknowledged)
    .padding(.horizontal, Theme.margin)
    .padding(.vertical, 12)
    .overlay(alignment: .top) { Hairline() }
  }

  /// A `PanelSection` with the margin around its content too, not only around its header.
  private func section(
    _ title: String, trailing: Text? = nil, @ViewBuilder content: () -> some View
  ) -> some View {
    let content = content()
    return PanelSection {
      HStack {
        Text(title).accessibilityAddTraits(.isHeader)
        Spacer()
        trailing
      }
    } rows: {
      content
        .fixedSize(horizontal: false, vertical: true)
        .padding(.horizontal, Theme.margin)
        .padding(.top, 4)
        .padding(.bottom, 6)
    }
  }

  @ViewBuilder private var incidents: some View {
    if let incidents = probe.incidents, !incidents.isEmpty {
      PanelSection {
        Text("Incidents").accessibilityAddTraits(.isHeader)
      } rows: {
        ForEach(incidents, id: \.id, content: incidentRow)
      }
    }
  }

  private func incidentRow(_ incident: Incident) -> some View {
    HStack(spacing: 10) {
      Text(incident.summary)
        .fontWeight(.medium)
        .textSelection(.enabled)
        .fixedSize(horizontal: false, vertical: true)
        .frame(maxWidth: .infinity, alignment: .leading)
      if let url = incident.webURL {
        Link(destination: url) {
          Image(systemName: "arrow.up.right").padding(4).contentShape(.rect)
        }
        .foregroundStyle(Theme.secondary)
        .accessibilityLabel("Open \(incident.summary)")
      }
      CommandButton(
        label: "Acknowledge \(incident.summary)", command: .acknowledgeIncident(id: incident.id),
        detail: detail
      ) {
        Text("Acknowledge")
      }
      .buttonStyle(PanelButtonStyle(isPrimary: true))
    }
    .padding(.horizontal, Theme.margin)
    .padding(.vertical, 7)
  }

  private func trend(_ disk: DiskSpace, _ dates: ClosedRange<Date>) -> some View {
    section(
      disk.trendTitle(now: .now),
      trailing: disk.trendMinimum.map {
        let text = "\(sizeText($0)) minimum"
        return Text("- - \(text)").accessibilityLabel(text)
      }
    ) {
      DiskTrend(disk: disk, dates: dates, color: probe.color)
    }
  }

  private func recentRuns(_ results: [ProbeResult]) -> some View {
    // Until the history has loaded, show the statuses that came with the probe, which are fewer.
    let statuses =
      results.isEmpty ? probe.statusStrip : results.prefix(48).reversed().map(\.status)
    return section(
      probe.runsTitle(count: statuses.count),
      trailing: Text(probe.runTimes(now: .now)).font(.system(size: 11, design: .monospaced))
    ) {
      if !statuses.isEmpty {
        // 48 bars fill the width.
        StatusStrip(statuses: statuses, barSize: CGSize(width: 5.2, height: 18))
          .frame(maxWidth: .infinity, alignment: .trailing)
      }
    }
  }

  @ViewBuilder private var message: some View {
    let text = probe.messageText
    if !text.characters.isEmpty {
      section("Last result") { Text(text).textSelection(.enabled) }
    }
  }

  @ViewBuilder private func history(_ runs: [StatusRun]) -> some View {
    if case .failed(let problem) = detail.history {
      section("History") { Text(problem).foregroundStyle(Theme.secondary) }
    } else if !runs.isEmpty {
      section("History") {
        VStack(spacing: 5) {
          ForEach(Array(runs.enumerated()), id: \.offset) { _, run in
            HStack {
              Text(run.status.rawValue).statusBar(run.status.color, height: 12)
              Spacer()
              Text(run.startText(now: .now))
                .font(.system(size: 12, design: .monospaced))
                .foregroundStyle(Theme.value)
            }
            .accessibilityElement(children: .combine)
          }
        }
      }
    }
  }

  private var footer: some View {
    VStack(alignment: .leading, spacing: 8) {
      if let note = detail.note {
        Text(note).font(.system(size: 12)).foregroundStyle(Theme.secondary).lineLimit(1).help(note)
      }
      actions
    }
    .padding(.horizontal, Theme.margin)
    .padding(.vertical, 12)
    .background(Theme.bar)
    .overlay(alignment: .top) { Hairline() }
  }

  private var actions: some View {
    HStack(spacing: 8) {
      if probe.canAcknowledge, let status = probe.conditionStatus {
        CommandButton(
          label: "Acknowledge \(status.rawValue) status",
          command: .acknowledge(probeID: probe.id, status: status), detail: detail
        ) {
          actionLabel("Acknowledge", symbol: "checkmark")
        }
        .buttonStyle(PanelButtonStyle(isPrimary: true, isLarge: true))
      } else if probe.canUndoAcknowledgement {
        CommandButton(
          label: "Undo acknowledgement", command: .undoAcknowledgement(probeID: probe.id),
          detail: detail
        ) {
          actionLabel("Undo", symbol: "arrow.uturn.backward")
        }
      }
      // The title changes to "Run now" as soon as a resumed probe is enabled, but the resume
      // command lasts until the new result arrives. So check both commands.
      let isRunning =
        detail.isPerforming(.run(probeID: probe.id))
        || detail.isPerforming(.setEnabled(probeID: probe.id, enabled: true))
      let title = probe.enabled ? "Run now" : "Resume"
      Button {
        Task {
          if probe.enabled { await detail.run(probe) } else { await detail.resume(probe) }
        }
      } label: {
        actionLabel(title, symbol: "play")
          .opacity(isRunning ? 0 : 1)
          .overlay { if isRunning { ProgressView().controlSize(.mini) } }
      }
      .disabled(isRunning)
      .accessibilityLabel(title)
      .accessibilityValue(isRunning ? "running" : "")
      if probe.enabled {
        CommandButton(
          label: "Pause", command: .setEnabled(probeID: probe.id, enabled: false), detail: detail
        ) {
          Image(systemName: "pause")
        }
      }
      Button(action: openInDashboard) { Image(systemName: "arrow.up.right") }
        .help("Open in dashboard")
        .accessibilityLabel("Open in dashboard")
    }
    .buttonStyle(PanelButtonStyle(isLarge: true))
  }

  private func actionLabel(_ title: String, symbol: String) -> some View {
    HStack(spacing: 7) {
      Image(systemName: symbol)
      Text(title)
    }
    .frame(maxWidth: .infinity)
  }
}

/// Sends a command, and is disabled until the store has the new status.
private struct CommandButton<Content: View>: View {
  let label: String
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
    .accessibilityLabel(label)
  }
}
