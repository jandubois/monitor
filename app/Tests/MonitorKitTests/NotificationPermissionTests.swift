import Testing

@testable import MonitorKit

@Suite struct NotificationPermissionTests {
  @Test(arguments: [
    (NotificationPermission.Answer.none, nil, nil),
    (.none, "Not allowed", "Notifications don't work: Not allowed"),
    // A request also fails if the user has denied the permission.
    (.denied, "Not allowed", "Notifications are off."),
    (.denied, nil, "Notifications are off."),
    (.allowed, "Not allowed", nil),
  ])
  func reportsAProblem(answer: NotificationPermission.Answer, error: String?, message: String?) {
    var permission = NotificationPermission()
    permission.answer = answer
    permission.requestError = error
    #expect(permission.problem?.message == message)
  }

  @Test func quittingWaitsForTheAnswerToThePrompt() {
    var permission = NotificationPermission()
    #expect(permission.canQuit)
    #expect(permission.quitTitle == "Quit Monitor")
    permission.isRequesting = true
    #expect(!permission.canQuit)
    #expect(permission.quitTitle == "Quit Monitor (answer the notification prompt first)")
    permission.answer = .denied
    #expect(permission.canQuit)
  }
}
