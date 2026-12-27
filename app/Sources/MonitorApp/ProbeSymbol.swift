import MonitorKit
import SwiftUI

/// The symbol for a probe's state.
struct ProbeSymbol: View {
  let probe: Probe

  var body: some View {
    let status = probe.status ?? .unknown
    if probe.inactiveReason != nil {
      Image(systemName: "circle.dotted").foregroundStyle(Theme.unknown)
    } else if probe.isAcknowledged {
      Image(systemName: "circle").foregroundStyle(status.color)
    } else {
      Image(systemName: status.symbolName).foregroundStyle(status.color)
    }
  }
}

extension ProbeStatus {
  fileprivate var symbolName: String {
    switch self {
    case .critical, .warning, .unknown: "circle.fill"
    case .attention: "diamond.fill"
    case .ok: "checkmark"
    }
  }

  var color: Color {
    switch self {
    case .critical: Theme.critical
    case .warning: Theme.warning
    case .attention: Theme.attention
    case .ok: Theme.ok
    case .unknown: Theme.unknown
    }
  }
}
