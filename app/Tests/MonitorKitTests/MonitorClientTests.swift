import Foundation
import Testing

@testable import MonitorKit

/// Answers every request of a session in memory.
final class StubProtocol: URLProtocol {
  enum Answer {
    case status(Int, Data)
    case redirect(to: String)
    case failure(URLError.Code)
  }
  nonisolated(unsafe) static var answer = Answer.failure(.unknown)
  nonisolated(unsafe) static var requests: [URLRequest] = []
  nonisolated(unsafe) static var bodies: [String?] = []

  override class func canInit(with request: URLRequest) -> Bool { true }
  override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
  override func stopLoading() {}

  /// URLSession turns a request's body into a stream before a `URLProtocol` sees it.
  private static func read(_ stream: InputStream) -> String {
    stream.open()
    defer { stream.close() }
    var buffer = [UInt8](repeating: 0, count: 1000)
    let count = stream.read(&buffer, maxLength: buffer.count)
    return String(decoding: buffer.prefix(max(count, 0)), as: UTF8.self)
  }

  override func startLoading() {
    Self.requests.append(request)
    Self.bodies.append(request.httpBodyStream.map(Self.read))
    func response(_ status: Int, headers: [String: String] = [:]) -> HTTPURLResponse {
      HTTPURLResponse(
        url: request.url!, statusCode: status, httpVersion: "HTTP/1.1", headerFields: headers)!
    }
    switch Self.answer {
    case .status(let status, let body):
      client?.urlProtocol(self, didReceive: response(status), cacheStoragePolicy: .notAllowed)
      client?.urlProtocol(self, didLoad: body)
      client?.urlProtocolDidFinishLoading(self)
    case .redirect(let location):
      var next = request
      next.url = URL(string: location)
      let redirect = response(302, headers: ["Location": location])
      client?.urlProtocol(self, wasRedirectedTo: next, redirectResponse: redirect)
      client?.urlProtocol(self, didReceive: redirect, cacheStoragePolicy: .notAllowed)
      client?.urlProtocolDidFinishLoading(self)
    case .failure(let code):
      client?.urlProtocol(self, didFailWithError: URLError(code))
    }
  }
}

// The stub's answer is shared, so the tests can't run in parallel.
@Suite(.serialized) struct MonitorClientTests {
  let client: MonitorClient
  let settings: ServerSettings

  init() throws {
    let configuration = URLSessionConfiguration.ephemeral
    configuration.protocolClasses = [StubProtocol.self]
    client = MonitorClient(configuration: configuration)
    settings = try ServerSettings(url: URL(string: "http://nas.local:8080/")!, token: "secret")
    StubProtocol.requests = []
    StubProtocol.bodies = []
  }

  @Test func sendsTheTokenAndReadsTheProbes() async throws {
    StubProtocol.answer = .status(200, try fixtureData())
    #expect(try await client.probes(settings).count == 14)
    let request = try #require(StubProtocol.requests.first)
    #expect(request.url?.absoluteString == "http://nas.local:8080/api/probe-configs")
    #expect(request.value(forHTTPHeaderField: "Authorization") == "Bearer secret")
    #expect(request.timeoutInterval == 10)
  }

  @Test func readsTheResultsOfAProbe() async throws {
    StubProtocol.answer = .status(200, try fixtureData("results"))
    let results = try await client.results(probeID: 1, settings)
    #expect(results.map(\.status) == [.critical, .ok, .ok])
    #expect(results.first?.executedAt == Date(timeIntervalSince1970: 1_798_356_268))
    #expect(
      results.map(\.metrics) == [
        Numbers([
          "free_bytes": 78_383_153_152, "total_bytes": 530_428_461_056, "free_gb": 73,
          "free_percent": 14.8,
        ]),
        Numbers(["free_bytes": 111_669_149_696]), nil,
      ])
    let request = try #require(StubProtocol.requests.first)
    #expect(request.httpMethod == "GET")
    #expect(request.url?.absoluteString == "http://nas.local:8080/api/results/1")
  }

  @Test func readsTheStatusRunsOfAProbe() async throws {
    StubProtocol.answer = .status(200, try fixtureData("changes"))
    let newest = Date(timeIntervalSince1970: 1_798_356_268)
    #expect(
      try await client.statusRuns(probeID: 1, settings) == [
        StatusRun(status: .critical, since: newest, isStartKnown: true),
        StatusRun(status: .ok, since: newest - 29 * 86400 - 7200, isStartKnown: false),
      ])
    #expect(
      StubProtocol.requests.first?.url?.absoluteString
        == "http://nas.local:8080/api/results/1/changes")
  }

  @Test(arguments: [
    (Command.run(probeID: 4), "POST", "probe-configs/4/run", nil),
    (
      .setEnabled(probeID: 4, enabled: true), "PUT", "probe-configs/4/enabled",
      #"{"enabled":true}"#
    ),
    (
      .setEnabled(probeID: 4, enabled: false), "PUT", "probe-configs/4/enabled",
      #"{"enabled":false}"#
    ),
    (
      .acknowledge(probeID: 4, status: .critical), "PUT", "probe-configs/4/acknowledge",
      #"{"status":"critical"}"#
    ),
    (.undoAcknowledgement(probeID: 4), "DELETE", "probe-configs/4/acknowledge", nil),
    (.acknowledgeIncident(id: 7), "PUT", "incidents/7/acknowledge", nil),
  ])
  func sendsCommand(command: Command, method: String, path: String, body: String?) async throws {
    StubProtocol.answer = .status(200, Data("{}".utf8))
    try await client.send(command, settings)
    let request = try #require(StubProtocol.requests.first)
    #expect(request.httpMethod == method)
    #expect(request.url?.absoluteString == "http://nas.local:8080/api/\(path)")
    #expect(request.value(forHTTPHeaderField: "Authorization") == "Bearer secret")
    #expect(StubProtocol.bodies == [body])
  }

  @Test func reportsAConflict() async {
    StubProtocol.answer = .status(409, Data())
    await #expect(throws: MonitorError.httpStatus(409)) {
      try await client.send(.acknowledge(probeID: 4, status: .critical), settings)
    }
  }

  @Test(arguments: [
    (401, MonitorError.tokenRejected), (403, .tokenRejected), (503, .httpStatus(503)),
    (200, .unreadableAnswer),
  ])
  func reportsProblem(status: Int, error: MonitorError) async {
    StubProtocol.answer = .status(status, Data("<html>".utf8))
    await #expect(throws: error) { try await client.probes(settings) }
  }

  @Test func reportsWhyItCannotConnect() async {
    StubProtocol.answer = .failure(.cannotFindHost)
    let error = await #expect(throws: MonitorError.self) { try await client.probes(settings) }
    guard case .cannotConnect(let reason) = error else {
      Issue.record("unexpected \(String(describing: error))")
      return
    }
    #expect(!reason.isEmpty)
  }

  @Test func refusesARedirect() async {
    StubProtocol.answer = .redirect(to: "http://other.example/api/probe-configs")
    await #expect(throws: MonitorError.httpStatus(302)) { try await client.probes(settings) }
    #expect(StubProtocol.requests.map(\.url?.host) == ["nas.local"])
  }
}
