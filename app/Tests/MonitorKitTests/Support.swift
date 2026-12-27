import Foundation
import Testing

@testable import MonitorKit

func fixtureData() throws -> Data {
  let url = Bundle.module.url(forResource: "Fixtures/probe-configs", withExtension: "json")!
  return try Data(contentsOf: url)
}

func decodeProbe(_ fields: String) throws -> Probe {
  let json = #"[{"id": 1, "name": "Disk", "enabled": true, \#(fields)}]"#
  return try #require(try Probe.decodeList(Data(json.utf8)).first)
}

func probe(
  _ id: Int, _ name: String = "Probe", watcher: String? = nil, enabled: Bool = true,
  status: ProbeStatus? = .ok, acknowledged: Bool? = nil, alarm: Bool? = nil,
  incidents: [Incident]? = nil, attentionCount: Int? = nil,
  summary: String? = nil, message: String? = nil
) -> Probe {
  Probe(
    id: id, name: name, watcherName: watcher, enabled: enabled, status: status,
    acknowledged: acknowledged, alarm: alarm, incidents: incidents,
    attentionCount: attentionCount, lastSummary: summary, lastMessage: message,
    lastExecutedAt: nil)
}
