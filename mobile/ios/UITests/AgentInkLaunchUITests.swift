import XCTest

final class AgentInkLaunchUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = false
    }

    @MainActor
    func testAppLaunchesAndDisplaysFoundationHeader() {
        let app = XCUIApplication()
        app.launch()
        XCTAssertTrue(app.staticTexts["AgentInk iPad"].waitForExistence(timeout: 5))
    }
}
