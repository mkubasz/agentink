import Testing
@testable import HubConnection

@Test func parsesInkdStatusViaSharedKmpFramework() throws {
    let service = try HubConnectionService(baseUrl: "http://127.0.0.1:8090")
    let payload = """
    {
      "version": "f107349",
      "render": "on",
      "webdav": "off",
      "projects": 3,
      "open_questions": 2,
      "agent_launch_enabled": true
    }
    """

    let snapshot = try service.parseStatus(json: payload)
    #expect(snapshot.version == "f107349")
    #expect(snapshot.projects == 3)
    #expect(snapshot.openQuestions == 2)
    #expect(snapshot.agentLaunchEnabled)
}

@Test func invalidBaseUrlThrowsSwiftErrorInsteadOfCrashing() {
    #expect(throws: Error.self) {
        _ = try HubConnectionService(baseUrl: "ftp://invalid.local")
    }
}
