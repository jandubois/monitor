import Charts
import MonitorKit
import SwiftUI

/// Shows how full a disk is.
struct DiskGauge: View {
  let disk: DiskSpace
  let color: Color

  var body: some View {
    HStack(spacing: 24) {
      dial
      VStack(spacing: 7) {
        row("Free", disk.free, color)
        if let minimum = disk.minimum { row("Minimum", minimum, Theme.primary) }
        row("Size", disk.size, Theme.primary)
      }
    }
    .padding(.horizontal, Theme.margin)
    .padding(.vertical, 16)
    .overlay(alignment: .top) { Hairline() }
  }

  private var dial: some View {
    ZStack {
      arc(1, Theme.hairline)
      arc(disk.usedShare, color)
      if let share = disk.minimumShare {
        Theme.primary.frame(width: 2, height: 20)
          .frame(height: 148, alignment: .top)
          .rotationEffect(.degrees(180 * share - 90))
      }
    }
    .frame(width: 148, height: 148)
    // The arcs fill only the upper half of the circle, so don't reserve space for all of it.
    .frame(height: 84, alignment: .top)
    .overlay(alignment: .bottom) {
      VStack(spacing: 0) {
        Text(disk.usedText).font(.system(size: 25, weight: .semibold, design: .monospaced))
        Text("used").font(.system(size: 11)).foregroundStyle(Theme.secondary)
      }
    }
    .accessibilityElement(children: .combine)
  }

  private func arc(_ share: Double, _ color: Color) -> some View {
    Circle().trim(from: 0, to: share / 2)
      .stroke(color, lineWidth: 10)
      .rotationEffect(.degrees(180))
      .frame(width: 128, height: 128)
  }

  private func row(_ title: String, _ bytes: Double, _ color: Color) -> some View {
    HStack {
      Text(title).font(Theme.titleFont).foregroundStyle(Theme.secondary)
      Spacer()
      Text(sizeText(bytes))
        .font(.system(size: 13, weight: .semibold, design: .monospaced))
        .foregroundStyle(color)
    }
    .accessibilityElement(children: .combine)
  }
}

/// Shows the free space over time.
struct DiskTrend: View {
  let disk: DiskSpace
  let dates: ClosedRange<Date>
  let color: Color

  var body: some View {
    Chart {
      if let minimum = disk.trendMinimum {
        RuleMark(y: .value("Minimum", minimum))
          .foregroundStyle(Theme.value)
          .lineStyle(StrokeStyle(lineWidth: 1, dash: [3, 3]))
      }
      ForEach(Array(disk.points.enumerated()), id: \.offset) { _, point in
        AreaMark(x: .value("Time", point.date), y: .value("Free", point.free))
          .foregroundStyle(color.opacity(0.13))
        LineMark(x: .value("Time", point.date), y: .value("Free", point.free))
          .foregroundStyle(color)
          .lineStyle(StrokeStyle(lineWidth: 2, lineJoin: .round))
      }
      PointMark(x: .value("Time", dates.upperBound), y: .value("Free", disk.free))
        .foregroundStyle(color)
        .symbolSize(38)
    }
    .chartXScale(domain: dates, range: .plotDimension(endPadding: 4))
    .chartYScale(domain: 0...disk.trendTop)
    .chartXAxis(.hidden)
    .chartYAxis(.hidden)
    .frame(height: 70)
    .overlay(alignment: .bottom) { Hairline() }
    .accessibilityElement(children: .ignore)
    .accessibilityLabel(disk.trendLabel(now: .now))
  }
}
