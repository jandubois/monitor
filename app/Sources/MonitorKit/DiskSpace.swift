import Foundation

/// The numbers in a JSON object that can hold anything. Its other values are left out.
public struct Numbers: Decodable, Equatable, Sendable {
  let values: [String: Double]

  init(_ values: [String: Double]) { self.values = values }

  public init(from decoder: any Decoder) throws {
    let container = try decoder.singleValueContainer()
    values = try container.decode([String: Entry].self).compactMapValues(\.number)
  }

  subscript(name: String) -> Double? { values[name] }

  private struct Entry: Decodable {
    let number: Double?

    init(from decoder: any Decoder) throws {
      number = try? decoder.singleValueContainer().decode(Double.self)
    }
  }
}

/// The space on a disk in bytes, from the results of a disk-space probe.
public struct DiskSpace: Equatable, Sendable {
  public struct Point: Equatable, Sendable {
    public let date: Date
    public let free: Double
  }

  public let free: Double
  public let size: Double
  /// The highest minimum set in the probe's arguments. The probe is critical below it. Nil if they
  /// don't set one. The probe also has a default for "Min Free GB". The server doesn't send that
  /// default, so it isn't included here.
  public let minimum: Double?
  /// The free space over time, oldest first.
  public let points: [Point]

  /// Returns nil if the newest result doesn't have the metrics. The results are newest first.
  public init?(results: [ProbeResult], arguments: Numbers?) {
    guard let metrics = results.first?.metrics, let free = metrics["free_bytes"],
      let size = metrics["total_bytes"], size > 0
    else { return nil }
    self.free = free
    self.size = size
    // The dashboard saves an argument under its display name, but older probes can still have the
    // other spelling. The probe ignores a minimum of 0.
    let minimums = [
      (arguments?["Min Free GB"] ?? arguments?["min_free_gb"]).map { $0 * gigabyte },
      (arguments?["Min Free Percent"] ?? arguments?["min_free_percent"]).map { $0 / 100 * size },
    ]
    minimum = minimums.compactMap(\.self).filter { $0 > 0 }.max()
    points = results.reversed().compactMap { result in
      result.metrics?["free_bytes"].map { Point(date: result.executedAt, free: $0) }
    }
  }

  public var usedShare: Double { usedShare(whenFree: free) }
  public var minimumShare: Double? { minimum.map(usedShare(whenFree:)) }

  private func usedShare(whenFree free: Double) -> Double { min(max(1 - free / size, 0), 1) }

  /// The dates of the trend, or nil if there is nothing to draw a line between.
  public var trendDates: ClosedRange<Date>? {
    guard let first = points.first?.date, let last = points.last?.date, first < last else {
      return nil
    }
    return first...last
  }

  /// The minimum, unless it is more than the disk can hold.
  public var trendMinimum: Double? { minimum.flatMap { $0 <= size ? $0 : nil } }

  /// The upper end of the trend's scale.
  public var trendTop: Double {
    max(points.map(\.free).max() ?? 0, trendMinimum ?? 0, 1) * 1.1
  }
}

/// The disk-space probe also counts 1024 * 1024 * 1024 bytes as a gigabyte when it checks the
/// minimum. But the free space in the built-in probe's messages is in units of 1000 * 1000 * 1000
/// bytes, so the number there is higher.
private let gigabyte = 1_073_741_824.0

/// The size in gigabytes or terabytes, such as "8.2 GB". It has a decimal point in every locale,
/// as in the probe's own messages.
public func sizeText(_ bytes: Double) -> String {
  let isLarge = bytes >= 1000 * gigabyte
  let amount = bytes / (isLarge ? 1024 * gigabyte : gigabyte)
  let digits = amount.formatted(
    .number.precision(.fractionLength(0...(amount < 100 ? 1 : 0)))
      .locale(Locale(identifier: "en_US")))
  return "\(digits) \(isLarge ? "TB" : "GB")"
}
