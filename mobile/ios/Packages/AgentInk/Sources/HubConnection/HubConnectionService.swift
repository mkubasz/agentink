import Foundation
import Shared

public struct HubStatusSnapshot: Sendable, Equatable {
    public let version: String
    public let projects: Int
    public let openQuestions: Int
    public let agentLaunchEnabled: Bool

    public init(version: String, projects: Int, openQuestions: Int, agentLaunchEnabled: Bool) {
        self.version = version
        self.projects = projects
        self.openQuestions = openQuestions
        self.agentLaunchEnabled = agentLaunchEnabled
    }
}

public final class HubConnectionService {
    private let facade: AgentInkHubFacade

    public init(baseUrl: String, bearerToken: String? = nil) throws {
        self.facade = try AgentInkHubFacade(baseUrl: baseUrl, bearerToken: bearerToken)
    }

    deinit {
        try? facade.close()
    }

    public func parseStatus(json: String) throws -> HubStatusSnapshot {
        let status = try facade.parseStatusJson(rawJson: json)
        return HubStatusSnapshot(
            version: status.version,
            projects: Int(status.projects),
            openQuestions: Int(status.openQuestions),
            agentLaunchEnabled: status.agentLaunchEnabled
        )
    }

    public func fetchStatus() async throws -> HubStatusSnapshot {
        let status = try await facade.fetchStatus()
        return HubStatusSnapshot(
            version: status.version,
            projects: Int(status.projects),
            openQuestions: Int(status.openQuestions),
            agentLaunchEnabled: status.agentLaunchEnabled
        )
    }
}
