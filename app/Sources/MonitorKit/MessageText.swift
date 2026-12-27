import Foundation

/// Returns the URL only if it is http or https. The URL comes from a probe, and any other kind
/// could open a file or an app.
func webURL(_ url: URL?) -> URL? {
  guard let url, ["http", "https"].contains(url.scheme?.lowercased()),
    let host = url.host(), !host.isEmpty
  else { return nil }
  return url
}

extension Incident {
  public var webURL: URL? { MonitorKit.webURL(url.flatMap { URL(string: $0) }) }
}

extension Probe {
  /// The last result's message, after its summary unless the message already starts with that.
  /// It is empty if there is neither.
  public var messageText: AttributedString {
    let source = (lastMessage ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
    let message = formatted(source)
    guard let lastSummary, !lastSummary.isEmpty, !source.hasPrefix(lastSummary),
      !String(message.characters).hasPrefix(lastSummary)
    else { return message }
    let summary = AttributedString(lastSummary)
    return source.isEmpty ? summary : summary + AttributedString("\n\n") + message
  }
}

private func formatted(_ markdown: String) -> AttributedString {
  // The parser handles only inline Markdown here, so it would leave the "- " of list items.
  let text = markdown.replacing(#/(?m)^([ \t]*)- /#) { "\($0.1)• " }
  guard
    var result = try? AttributedString(
      markdown: text, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace))
  else { return AttributedString(markdown) }
  for run in result.runs where run.link != nil {
    result[run.range].link = webURL(run.link)
  }
  return result
}
