// swift-tools-version: 6.2

import PackageDescription

let package = Package(
  name: "Monitor",
  platforms: [.macOS(.v26)],
  dependencies: [
    .package(url: "https://github.com/sindresorhus/KeyboardShortcuts", from: "3.1.0")
  ],
  targets: [
    .target(name: "MonitorKit"),
    .executableTarget(name: "MonitorApp", dependencies: ["MonitorKit", "KeyboardShortcuts"]),
    .testTarget(
      name: "MonitorKitTests",
      dependencies: ["MonitorKit"],
      resources: [.copy("Fixtures")]
    ),
  ]
)
