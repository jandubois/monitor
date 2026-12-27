import Foundation
import Testing

@testable import MonitorKit

@Suite struct DiskSpaceTests {
  let gigabyte = 1_073_741_824.0
  let now = Date(timeIntervalSince1970: 1_000_000)

  func disk(
    free: [Double], size: Double = 500, arguments: [String: Double] = [:]
  ) -> DiskSpace? {
    let results = free.enumerated().map { index, free in
      diskResult(free: free, size: size, at: now - Double(index) * 3600)
    }
    return DiskSpace(results: results, arguments: Numbers(arguments))
  }

  @Test func needsTheMetricsOfTheNewestResult() throws {
    let results: [ProbeResult] = try decodeAnswer(fixtureData("results"))
    #expect(DiskSpace(results: results, arguments: nil)?.points.count == 2)
    // The size in the second result is a string, and the third doesn't have metrics.
    #expect(DiskSpace(results: Array(results[1...]), arguments: nil) == nil)
    #expect(DiskSpace(results: Array(results[2...]), arguments: nil) == nil)
    #expect(DiskSpace(results: [], arguments: nil) == nil)
    #expect(disk(free: [0], size: 0) == nil)
  }

  @Test(
    arguments: [
      ([:], nil), (["Min Free GB": 0], nil), (["Min Free GB": 20], 20), (["min_free_gb": 20], 20),
      (["Min Free Percent": 10], 50), (["min_free_percent": 10], 50),
      // The probe is critical below either minimum, so the higher one counts.
      (["Min Free GB": 20, "Min Free Percent": 10], 50),
      (["Min Free GB": 60, "Min Free Percent": 10], 60),
    ] as [([String: Double], Double?)])
  func findsTheMinimum(arguments: [String: Double], minimum: Double?) throws {
    let disk = try #require(disk(free: [100], arguments: arguments))
    #expect(disk.minimum == minimum.map { $0 * gigabyte })
  }

  @Test(arguments: [(100.0, 0.8, "80%"), (600, 0, "0%"), (-1, 1, "100%")])
  func calculatesTheUsedShare(free: Double, share: Double, text: String) throws {
    let disk = try #require(disk(free: [free], arguments: ["Min Free GB": 50]))
    #expect(disk.usedShare == share)
    #expect(disk.usedText == text)
    #expect(disk.minimumShare == 0.9)
  }

  @Test func theTrendIncludesTheMinimum() throws {
    let low = try #require(disk(free: [8, 40], arguments: ["Min Free GB": 20]))
    #expect(low.points.map(\.free) == [40 * gigabyte, 8 * gigabyte])
    #expect(low.trendDates == (now - 3600)...now)
    #expect(low.trendMinimum == 20 * gigabyte)
    #expect(low.trendTop == 40 * gigabyte * 1.1)
    let high = try #require(disk(free: [8, 40], arguments: ["Min Free GB": 60]))
    #expect(high.trendTop == 60 * gigabyte * 1.1)
    // The disk can't hold the minimum.
    let tooHigh = try #require(disk(free: [8, 40], arguments: ["Min Free GB": 600]))
    #expect(tooHigh.trendMinimum == nil)
    #expect(tooHigh.trendTop == 40 * gigabyte * 1.1)
    #expect(tooHigh.minimumShare == 0)
  }

  @Test func hasNoTrendWithoutTwoTimes() {
    #expect(disk(free: [8])?.trendDates == nil)
    let results = [8.0, 9].map { diskResult(free: $0, size: 500, at: now) }
    #expect(DiskSpace(results: results, arguments: nil)?.trendDates == nil)
  }

  @Test(arguments: [
    (0.0, "0 GB"), (8.2, "8.2 GB"), (20, "20 GB"), (494.4, "494 GB"), (999, "999 GB"),
    (3686.4, "3.6 TB"),
  ])
  func writesASize(gigabytes: Double, text: String) {
    #expect(sizeText(gigabytes * gigabyte) == text)
  }
}
