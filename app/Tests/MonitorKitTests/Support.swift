import Foundation
import Testing

@testable import MonitorKit

func fixtureData(_ name: String = "probe-configs") throws -> Data {
  let url = Bundle.module.url(forResource: "Fixtures/\(name)", withExtension: "json")!
  return try Data(contentsOf: url)
}

func fixtureProbes() throws -> [Probe] { try decodeAnswer(fixtureData()) }

func decodeProbe(_ fields: String) throws -> Probe {
  let json = #"[{"id": 1, "name": "Disk", "enabled": true, "timeout_seconds": 30, \#(fields)}]"#
  let probes: [Probe] = try decodeAnswer(Data(json.utf8))
  return try #require(probes.first)
}

func probe(
  _ id: Int, _ name: String = "Probe", watcher: String? = nil, enabled: Bool = true,
  status: ProbeStatus? = .ok, condition: ProbeStatus? = nil, overdue: Bool? = nil,
  acknowledged: Bool? = nil, alarm: Bool? = nil,
  incidents: [Incident]? = nil, attentionCount: Int? = nil, recent: [ProbeStatus]? = nil,
  summary: String? = nil, message: String? = nil, lastRun: Date? = nil, nextRun: Date? = nil,
  arguments: Numbers? = nil
) -> Probe {
  Probe(
    id: id, name: name, watcherName: watcher, enabled: enabled, timeoutSeconds: 30, status: status,
    conditionStatus: condition ?? status, overdue: overdue,
    acknowledged: acknowledged, alarm: alarm, incidents: incidents,
    attentionCount: attentionCount, recentStatuses: recent, lastSummary: summary,
    lastMessage: message, lastExecutedAt: lastRun, nextRunAt: nextRun, arguments: arguments)
}

extension ProbeResult {
  init(status: ProbeStatus, executedAt: Date) {
    self.init(status: status, executedAt: executedAt, metrics: nil)
  }
}

func incident(_ id: Int, _ summary: String = "Incident", url: String? = nil) -> Incident {
  Incident(id: id, summary: summary, url: url)
}

/// A result of the disk-space probe with sizes in gigabytes.
func diskResult(free: Double, size: Double, at date: Date) -> ProbeResult {
  let gigabyte = 1_073_741_824.0
  return ProbeResult(
    status: .ok, executedAt: date,
    metrics: Numbers(["free_bytes": free * gigabyte, "total_bytes": size * gigabyte]))
}
