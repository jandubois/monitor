import AppKit
import MonitorKit

/// What the menu bar shows for a state. The image is a template, which macOS tints to suit the
/// menu bar. Symbols inside the text have a color of their own.
@MainActor struct MenuBarTitle {
  private(set) var image: NSImage?
  private(set) var text = NSAttributedString()
  private(set) var isDimmed = false

  init(state: MonitorStore.State) {
    switch state {
    case .notConfigured:
      image = Self.symbol("gearshape")
    case .connecting:
      image = Self.symbol("ellipsis.circle")
    case .unreachable(_, let lastUpdate):
      image = Self.symbol("wifi.exclamationmark")
      isDimmed = true
      if let lastUpdate {
        text = Self.join([NSAttributedString(string: updateTime(lastUpdate, now: .now))])
      }
    case .current(let probes, _):
      let list = ProbeList(probes)
      var parts: [NSAttributedString] = []
      if list.alarmCount > 0 {
        let count = "\(list.alarmCount)"
        switch list.worstAlarm {
        case .critical: parts.append(Self.part("circle.fill", .systemRed, count))
        case .warning: parts.append(Self.part("circle.fill", .systemYellow, count))
        default:
          image = Self.symbol("circle.fill")
          parts.append(NSAttributedString(string: count))
        }
      }
      if list.attentionCount > 0 {
        parts.append(Self.part("diamond.fill", .systemBlue, "\(list.attentionCount)"))
      }
      if parts.isEmpty {
        image = Self.symbol("checkmark.circle")
      } else {
        text = Self.join(parts)
      }
    }
  }

  private static func symbol(_ name: String) -> NSImage? {
    NSImage(systemSymbolName: name, accessibilityDescription: nil)
  }

  private static func join(_ parts: [NSAttributedString]) -> NSAttributedString {
    let result = NSMutableAttributedString()
    for part in parts {
      if result.length > 0 { result.append(NSAttributedString(string: "  ")) }
      result.append(part)
    }
    let whole = NSRange(location: 0, length: result.length)
    result.addAttribute(.font, value: font, range: whole)
    return result
  }

  private static func part(_ symbol: String, _ color: NSColor, _ text: String)
    -> NSAttributedString
  {
    let configuration = NSImage.SymbolConfiguration(pointSize: font.pointSize, weight: .regular)
      .applying(.init(paletteColors: [color]))
    let attachment = NSTextAttachment()
    if let image = Self.symbol(symbol)?.withSymbolConfiguration(configuration) {
      attachment.image = image
      // Centers the symbol on the digits.
      attachment.bounds = NSRect(
        x: 0, y: (font.capHeight - image.size.height) / 2,
        width: image.size.width, height: image.size.height)
    }
    let result = NSMutableAttributedString(attachment: attachment)
    result.append(NSAttributedString(string: " \(text)"))
    return result
  }

  private static var font: NSFont { .menuBarFont(ofSize: 0) }
}
