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
  /// The status with a capital letter, or why the probe is inactive.
  public var stateTitle: String {
    let state = inactiveReason?.label ?? (status ?? .unknown).rawValue
    return state == "ok" ? "OK" : state.prefix(1).uppercased() + state.dropFirst()
  }

  /// What to show after the title, such as " since 12:21 PM, acknowledged". The latest run is nil
  /// until the history has loaded.
  public func stateSuffix(
    latestRun: StatusRun?, now: Date, formatTime: (Date) -> String
  ) -> String {
    guard inactiveReason == nil else { return "" }
    var text = ""
    if status != conditionStatus, let count = incidents?.count, count > 0 {
      text = " until you acknowledge \(count == 1 ? "1 incident" : "\(count) incidents")"
    } else if let latestRun, latestRun.status == status {
      text =
        latestRun.isStartKnown
        ? " since \(formatTime(latestRun.since))"
        : " for over \(shortAge(of: latestRun.since, now: now))"
    }
    if overdue == true { text += ", overdue" }
    if isAcknowledged { text += ", acknowledged" }
    return text
  }

  /// The times of the last and the next run, such as "4m ago, next in 56m".
  public func runTimes(now: Date) -> String {
    var times: [String] = []
    if let lastExecutedAt { times.append("\(shortAge(of: lastExecutedAt, now: now)) ago") }
    if overdue == true {
      times.append("overdue")
    } else if enabled, let nextRunAt {
      times.append(nextRunAt > now ? "next in \(shortAge(of: now, now: nextRunAt))" : "due now")
    }
    return times.joined(separator: ", ")
  }

  /// The title for a number of statuses. The number can be 0 for a probe that has run, if the
  /// history hasn't loaded and the server is too old to send recent statuses with the probe.
  public func runsTitle(count: Int) -> String {
    if count > 1 { return "Last \(count) runs" }
    return count == 1 || lastExecutedAt != nil ? "Last run" : "No runs yet"
  }
}

extension DiskSpace {
  public var usedText: String { usedShare.formatted(.percent.precision(.fractionLength(0))) }

  /// Names the time since the first point, such as "Free space, last 4 days".
  public func trendTitle(now: Date) -> String { "Free space, \(trendSpan(now: now))" }

  /// Describes the trend for VoiceOver.
  public func trendLabel(now: Date) -> String {
    let first = sizeText(points.first?.free ?? free)
    let text = "In the \(trendSpan(now: now)), free space went from \(first) to \(sizeText(free))"
    return trendMinimum.map { "\(text), and the minimum is \(sizeText($0))" } ?? text
  }

  private func trendSpan(now: Date) -> String {
    let minutes = now.timeIntervalSince(points.first?.date ?? now) / 60
    return switch minutes {
    case ..<1.5: "last minute"
    case ..<120: "last \(Int(minutes.rounded())) minutes"
    case ..<(48 * 60): "last \(Int((minutes / 60).rounded())) hours"
    default: "last \(Int((minutes / 60 / 24).rounded())) days"
    }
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
