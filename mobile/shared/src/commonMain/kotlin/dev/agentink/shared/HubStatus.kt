package dev.agentink.shared

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

val AgentInkJson: Json = Json {
    ignoreUnknownKeys = true
    explicitNulls = false
}

/**
 * Contract mirror of `internal/platform/api/types.go` (`Status`, `GET /v1/status`).
 */
@Serializable
data class HubStatus(
    val version: String,
    @SerialName("data_dir") val dataDir: String = "",
    val render: String = "off",
    val webdav: String = "off",
    val http: String? = null,
    val projects: Int = 0,
    @SerialName("open_questions") val openQuestions: Int = 0,
    @SerialName("agent_launch_enabled") val agentLaunchEnabled: Boolean = false,
    @SerialName("max_active_missions") val maxActiveMissions: Int = 0,
    @SerialName("agent_profiles") val agentProfiles: List<AgentProfileSummary> = emptyList(),
)

@Serializable
data class AgentProfileSummary(
    val id: String,
    val label: String,
    @SerialName("default_model") val defaultModel: String = "",
    @SerialName("default_effort") val defaultEffort: String = "",
)

/**
 * Contract mirror of `internal/platform/api/types.go` (`Error`, non-2xx JSON body).
 */
@Serializable
data class HubApiError(
    val error: String,
    @SerialName("mission_id") val missionId: String? = null,
)
