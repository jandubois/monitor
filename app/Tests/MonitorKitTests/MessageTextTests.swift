import Foundation
import Testing

@testable import MonitorKit

@Suite struct MessageTextTests {
  func text(_ message: String?, summary: String? = nil) -> String {
    String(probe(1, summary: summary, message: message).messageText.characters)
  }

  @Test func showsListItemsWithABullet() {
    #expect(text("Two:\n\n- **a**: 1 - 2\n  - `b`") == "Two:\n\n• a: 1 - 2\n  • b")
  }

  @Test func dropsBlankLinesAtTheEnd() {
    #expect(text("- a\n\n") == "• a")
  }

  @Test func keepsOnlyWebLinks() {
    let message = "[a](https://example.com/1) [b](file:///etc/hosts) [c](javascript:x) [d](/e)"
    let text = probe(1, message: message).messageText
    #expect(String(text.characters) == "a b c d")
    #expect(text.runs.compactMap(\.link?.absoluteString) == ["https://example.com/1"])
  }

  @Test(arguments: [
    ("https://example.com/101", true), ("HTTP://example.com", true), ("ftp://example.com", false),
    ("javascript:alert(1)", false), ("file:///etc/hosts", false), ("https://", false), ("", false),
  ])
  func opensOnlyWebURLs(url: String, isWeb: Bool) {
    #expect((incident(1, url: url).webURL != nil) == isWeb)
  }

  @Test func anIncidentCanLackAURL() {
    #expect(incident(1).webURL == nil)
  }

  @Test func showsTheSummaryOnlyIfTheMessageDoesNotStartWithIt() {
    #expect(text("3 repos\n\n- a", summary: "3 repos") == "3 repos\n\n• a")
    #expect(text("**3 repos**: a", summary: "3 repos") == "3 repos: a")
    #expect(text("Exit code 1", summary: "*Failed*") == "*Failed*\n\nExit code 1")
    #expect(text("", summary: "Sent") == "Sent")
    #expect(text(nil) == "")
  }
}
