import Foundation

/// The age of a result, such as "32m". A date in the future, from a server whose clock is
/// ahead, counts as new.
public func shortAge(of date: Date, now: Date) -> String {
  let minutes = Int(now.timeIntervalSince(date)) / 60
  return switch minutes {
  case ..<1: "<1m"
  case ..<60: "\(minutes)m"
  case ..<(24 * 60): "\(minutes / 60)h"
  default: "\(minutes / (24 * 60))d"
  }
}

/// The time of day, with the date in front if that isn't today.
public func updateTime(
  _ date: Date, now: Date, calendar: Calendar = .current, locale: Locale = .current
) -> String {
  var format = Date.FormatStyle(
    locale: locale, calendar: calendar, timeZone: calendar.timeZone
  ).hour().minute()
  if !calendar.isDate(date, inSameDayAs: now) { format = format.month(.abbreviated).day() }
  return date.formatted(format)
}

extension MonitorStore.State {
  /// The menu bar item in words.
  public func accessibilityLabel(lastUpdate formatTime: (Date) -> String) -> String {
    let text: String
    switch self {
    case .notConfigured: text = "not set up"
    case .connecting: text = "connecting"
    case .unreachable(_, let lastUpdate):
      let update = lastUpdate.map { "last update \(formatTime($0))" } ?? "no update yet"
      text = "no current data, \(update)"
    case .current(let probes, _):
      let list = ProbeList(probes)
      var parts: [String] = []
      if list.alarmCount > 0 {
        parts.append(list.alarmCount == 1 ? "1 alarm" : "\(list.alarmCount) alarms")
      }
      if list.attentionCount > 0 { parts.append("\(list.attentionCount) waiting") }
      text = parts.isEmpty ? "no alarms" : parts.joined(separator: ", ")
    }
    return "Monitor: \(text)"
  }
}
