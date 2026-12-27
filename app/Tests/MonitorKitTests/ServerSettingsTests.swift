import Foundation
import Testing

@testable import MonitorKit

@Suite struct ServerSettingsTests {
  @Test func trimsWhitespace() throws {
    let url = try ServerSettings.parseURL("  http://nas.local:8080\n")
    #expect(url.absoluteString == "http://nas.local:8080")
    #expect(try ServerSettings(url: url, token: " secret\n").token == "secret")
  }

  @Test(arguments: ["nas.local:8080", "ftp://nas.local", "http://", "http://my nas", "file:///x"])
  func rejectsURL(text: String) {
    #expect(throws: SettingsProblem.invalidURL) { try ServerSettings.parseURL(text) }
  }

  @Test(arguments: [
    ("http://nas.local:8080", "http://nas.local:8080/probes/4"),
    ("https://home.example/monitor/", "https://home.example/monitor/probes/4"),
  ])
  func linksToAProbesPage(server: String, page: String) throws {
    let settings = try ServerSettings(url: ServerSettings.parseURL(server), token: "secret")
    #expect(settings.dashboardURL(probeID: 4).absoluteString == page)
  }

  @Test func reportsWhatIsMissing() throws {
    #expect(throws: SettingsProblem.missingURL) { try ServerSettings.parseURL(" ") }
    let url = try #require(URL(string: "http://nas.local"))
    #expect(throws: SettingsProblem.missingToken) { try ServerSettings(url: url, token: " ") }
  }
}
