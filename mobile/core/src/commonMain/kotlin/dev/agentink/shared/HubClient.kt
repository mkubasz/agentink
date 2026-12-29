package dev.agentink.shared

import dev.agentink.shared.platform.createPlatformHttpClient
import io.ktor.client.HttpClient
import io.ktor.client.request.get
import io.ktor.client.request.header
import io.ktor.client.statement.bodyAsText
import io.ktor.http.HttpHeaders
import io.ktor.http.isSuccess
import kotlinx.serialization.json.Json

class HubClientException(
    val statusCode: Int,
    override val message: String,
    val missionId: String? = null,
) : Exception(message)

/**
 * Thin, multiplatform HTTP client for AgentInk's `inkd` HTTP API.
 */
class HubClient(
    private val config: HubConfig,
    private val httpClient: HttpClient = createPlatformHttpClient(),
    private val json: Json = AgentInkJson,
    private val ownsHttpClient: Boolean = true,
) {
    suspend fun fetchStatus(): HubStatus {
        val response = httpClient.get("${config.normalizedBaseUrl}/v1/status") {
            config.bearerToken?.takeIf { it.isNotBlank() }?.let { token ->
                header(HttpHeaders.Authorization, "Bearer $token")
            }
        }
        val body = response.bodyAsText()
        if (!response.status.isSuccess()) {
            val apiError = runCatching { json.decodeFromString<HubApiError>(body) }.getOrNull()
            throw HubClientException(
                statusCode = response.status.value,
                message = apiError?.error ?: "HTTP ${response.status.value}",
                missionId = apiError?.missionId,
            )
        }
        return json.decodeFromString<HubStatus>(body)
    }

    suspend fun isLive(): Boolean {
        val response = httpClient.get("${config.normalizedBaseUrl}/healthz/live") {
            config.bearerToken?.takeIf { it.isNotBlank() }?.let { token ->
                header(HttpHeaders.Authorization, "Bearer $token")
            }
        }
        return response.status.isSuccess()
    }

    fun close() {
        if (ownsHttpClient) {
            httpClient.close()
        }
    }
}
