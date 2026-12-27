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

  override class func canInit(with request: URLRequest) -> Bool { true }
  override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
  override func stopLoading() {}

  override func startLoading() {
    Self.requests.append(request)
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
  }

  @Test func sendsTheTokenAndReadsTheProbes() async throws {
    StubProtocol.answer = .status(200, try fixtureData())
    #expect(try await client.probes(settings).count == 14)
    let request = try #require(StubProtocol.requests.first)
    #expect(request.url?.absoluteString == "http://nas.local:8080/api/probe-configs")
    #expect(request.value(forHTTPHeaderField: "Authorization") == "Bearer secret")
    #expect(request.timeoutInterval == 10)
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
