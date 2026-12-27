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

extension Probe {
  /// The status and the times of the last and the next run, such as "ok · 4m ago, next in 56m".
  public func stateLine(now: Date) -> String {
    var state = inactiveReason?.label ?? (status ?? .unknown).rawValue
    if isAcknowledged { state += ", acknowledged" }
    var times: [String] = []
    if let lastExecutedAt { times.append("\(shortAge(of: lastExecutedAt, now: now)) ago") }
    if overdue == true {
      times.append("overdue")
    } else if enabled, let nextRunAt {
      times.append(nextRunAt > now ? "next in \(shortAge(of: now, now: nextRunAt))" : "due now")
    }
    return times.isEmpty ? state : "\(state) · \(times.joined(separator: ", "))"
  }
}

extension ProbeCount {
  /// The count in words, such as "3 alarms". The number is nil without current statuses.
  public func text(_ number: Int?) -> String {
    guard let number else { return "\(title): no current data" }
    return switch self {
    case .alarms: number == 1 ? "1 alarm" : "\(number) alarms"
    case .waiting: "\(number) waiting"
    case .ok: "\(number) ok"
    case .muted: "\(number) muted"
    }
  }
}

extension StatusRun {
  /// When the probe's status changed to this one, such as "started 32m ago".
  public func startText(now: Date) -> String {
    let age = shortAge(of: since, now: now)
    return isStartKnown ? "started \(age) ago" : "started over \(age) ago"
  }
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
      let parts = [ProbeCount.alarms, .waiting].filter { list.count($0) > 0 }
        .map { $0.text(list.count($0)) }
      text = parts.isEmpty ? "no alarms" : parts.joined(separator: ", ")
    }
    return "Monitor: \(text)"
  }
}
