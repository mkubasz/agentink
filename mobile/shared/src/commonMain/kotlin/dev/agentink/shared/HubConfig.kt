package dev.agentink.shared

/**
 * Connection configuration for talking to an AgentInk hub (`inkd`) over HTTP.
 */
data class HubConfig(
    val baseUrl: String,
    val bearerToken: String? = null,
) {
    val normalizedBaseUrl: String = normalizeBaseUrl(baseUrl)

    init {
        require(normalizedBaseUrl.startsWith("http://") || normalizedBaseUrl.startsWith("https://")) {
            "Hub baseUrl must use http:// or https://, got: '$baseUrl'"
        }
    }

    companion object {
        private fun normalizeBaseUrl(raw: String): String =
            raw.trim().trimEnd('/')
    }
}
