import Foundation
import Testing

@testable import MonitorKit

@Suite struct WordingTests {
  let now = Date(timeIntervalSince1970: 1_798_356_609)  // 2026-12-27 07:30:09 UTC

  @Test(arguments: [
    (-5.0, "<1m"), (59, "<1m"), (60, "1m"), (3599, "59m"), (3600, "1h"), (86399, "23h"),
    (86400, "1d"), (300_000, "3d"),
  ])
  func formatsAge(seconds: Double, text: String) {
    #expect(shortAge(of: now - seconds, now: now) == text)
  }

  @Test func addsTheDateToATimeBeforeToday() {
    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = .gmt
    let locale = Locale(identifier: "en_GB")
    func text(_ secondsAgo: Double) -> String {
      updateTime(now - secondsAgo, now: now, calendar: calendar, locale: locale)
    }
    #expect(text(60) == "07:29")
    // What joins the two parts depends on the macOS version.
    #expect(text(8 * 3600).hasPrefix("26 Dec"))
    #expect(text(8 * 3600).hasSuffix("23:30"))
  }

  @Test func describesTheMenuBarItemInWords() {
    func label(_ state: MonitorStore.State) -> String {
      state.accessibilityLabel { _ in "07:29" }
    }
    let alarm = probe(1, status: .critical, alarm: true)
    let waiting = probe(2, status: .attention, attentionCount: 10)
    #expect(label(.current([alarm, alarm, waiting], now)) == "Monitor: 2 alarms, 10 waiting")
    #expect(label(.current([alarm], now)) == "Monitor: 1 alarm")
    #expect(label(.current([], now)) == "Monitor: no alarms")
    #expect(
      label(.unreachable(.tokenRejected, lastUpdate: now))
        == "Monitor: no current data, last update 07:29")
    #expect(
      label(.unreachable(.tokenRejected, lastUpdate: nil))
        == "Monitor: no current data, no update yet")
    #expect(label(.connecting) == "Monitor: connecting")
    #expect(label(.notConfigured(.missingURL)) == "Monitor: not set up")
  }
}
