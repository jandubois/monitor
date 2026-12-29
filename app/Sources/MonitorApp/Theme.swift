import AppKit
import MonitorKit
import SwiftUI

/// The colors and measures of the popover. Each color follows the system appearance.
enum Theme {
  static let panel = color(dark: 0x15181D, light: 0xFFFFFF)
  static let bar = color(dark: 0x1B1F25, light: 0xF3F5F7)
  static let hairline = color(dark: 0x2B3038, light: 0xDDE1E7)
  static let button = color(dark: 0x242932, light: 0xE4E8ED)

  static let primary = color(dark: 0xF2F4F7, light: 0x1A1F27)
  static let secondary = color(dark: 0x9AA4B2, light: 0x5B6573)
  static let value = color(dark: 0xC9D0DA, light: 0x3A4350)
  static let dim = color(dark: 0x8B95A3, light: 0x7A8492)

  static let critical = color(dark: 0xFF6257, light: 0xCF2F25)
  static let warning = color(dark: 0xF5B83D, light: 0xD08A00)
  static let attention = color(dark: 0x5AA9FF, light: 0x1F6FD1)
  static let ok = color(dark: 0x4FAE7B, light: 0x2F9461)
  static let unknown = secondary

  static let titleFont = Font.system(size: 11, weight: .semibold)
  /// The space at the sides of the popover's content.
  static let margin: CGFloat = 14

  private static func color(dark: Int, light: Int) -> Color {
    Color(
      nsColor: NSColor(name: nil) { appearance in
        let isDark = appearance.bestMatch(from: [.aqua, .darkAqua]) == .darkAqua
        let rgb = isDark ? dark : light
        return NSColor(
          srgbRed: CGFloat(rgb >> 16) / 255, green: CGFloat(rgb >> 8 & 0xFF) / 255,
          blue: CGFloat(rgb & 0xFF) / 255, alpha: 1)
      })
  }
}

struct Hairline: View {
  var body: some View { Theme.hairline.frame(height: 1) }
}

struct PanelSection<Header: View, Rows: View>: View {
  @ViewBuilder let header: Header
  @ViewBuilder let rows: Rows

  var body: some View {
    VStack(alignment: .leading, spacing: 0) {
      header
        .font(Theme.titleFont)
        .foregroundStyle(Theme.secondary)
        .padding(.horizontal, Theme.margin)
        .padding(.bottom, 3)
      rows
    }
    .padding(.top, 9)
    .padding(.bottom, 6)
    .frame(maxWidth: .infinity, alignment: .leading)
    .overlay(alignment: .top) { Hairline() }
  }
}

struct StatusStrip: View {
  /// Oldest first.
  let statuses: [ProbeStatus]
  var barSize = CGSize(width: 4, height: 14)

  var body: some View {
    HStack(spacing: 2) {
      ForEach(Array(statuses.enumerated()), id: \.offset) { _, status in
        RoundedRectangle(cornerRadius: 1).fill(status.color)
          .frame(width: barSize.width, height: barSize.height)
      }
    }
    .accessibilityHidden(true)
  }
}

/// Not a `ButtonStyle`, because that can't tell whether the button has the keyboard focus.
struct PanelButtonStyle: PrimitiveButtonStyle {
  var isPrimary = false
  var isLarge = false
  /// Whether the button is in a highlighted row. The highlight has the button's usual color, so
  /// the button needs a different one there.
  var isOnHighlight = false

  func makeBody(configuration: Configuration) -> some View {
    Button(configuration)
      .buttonStyle(PanelButtonLook(style: self))
      .focusRing(cornerRadius: 7)
  }
}

/// The look of a panel button, without the focus ring.
struct PanelButtonLook: ButtonStyle {
  var style = PanelButtonStyle()
  @Environment(\.isEnabled) private var isEnabled

  func makeBody(configuration: Configuration) -> some View {
    let (isPrimary, isLarge) = (style.isPrimary, style.isLarge)
    configuration.label
      .font(.system(size: isLarge ? 13 : 12, weight: isPrimary || isLarge ? .semibold : .medium))
      .foregroundStyle(isPrimary ? Theme.panel : Theme.primary)
      .frame(minWidth: isLarge ? 16 : 14, minHeight: isLarge ? 22 : 16)
      .padding(.horizontal, 9)
      .padding(.vertical, 6)
      .background(
        isPrimary ? Theme.primary : style.isOnHighlight ? Theme.panel : Theme.button,
        in: .rect(cornerRadius: 7)
      )
      .contentShape(.rect)
      .opacity(!isEnabled ? 0.4 : configuration.isPressed ? 0.7 : 1)
  }
}

private struct FocusRing: ViewModifier {
  let cornerRadius: CGFloat
  @FocusState private var isFocused: Bool

  func body(content: Content) -> some View {
    content
      .focused($isFocused)
      .focusEffectDisabled()
      .overlay {
        if isFocused {
          let shape = RoundedRectangle(cornerRadius: cornerRadius)
          // The system's color is translucent. It needs the panel's color behind it to stand out
          // from a primary button.
          shape.strokeBorder(Theme.panel, lineWidth: 3)
            .overlay {
              shape.strokeBorder(Color(nsColor: .keyboardFocusIndicatorColor), lineWidth: 3)
            }
            .allowsHitTesting(false)
        }
      }
  }
}

extension ProbeStatus {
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

extension Probe {
  var color: Color { inactiveReason == nil ? (status ?? .unknown).color : Theme.unknown }
}

extension View {
  /// Draws a ring just inside the control's edges while the control has the keyboard focus. The
  /// system's ring is outside the control, where the popover's edges can cut it off.
  func focusRing(cornerRadius: CGFloat = 5) -> some View {
    modifier(FocusRing(cornerRadius: cornerRadius))
  }

  /// Adds a colored bar at the leading side of the view. The bar is as high as the view unless a
  /// height is given.
  func statusBar(_ color: Color, isOutlined: Bool = false, height: CGFloat? = nil) -> some View {
    padding(.leading, 15)
      .overlay(alignment: .leading) {
        let shape = RoundedRectangle(cornerRadius: 2)
        Group {
          if isOutlined { shape.strokeBorder(color) } else { shape.fill(color) }
        }
        .frame(width: 4, height: height)
      }
  }
}
