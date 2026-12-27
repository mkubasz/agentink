package dev.agentink.shared

/**
 * Narrow Swift-facing entry point into the shared KMP core.
 *
 * Every public constructor and function in this file MUST carry `@Throws(Throwable::class)`
 * (enforced at compile time by the Gradle `checkSwiftErrors` task) so Kotlin exceptions are
 * surfaced as Swift `Error` values instead of aborting the iPad app.
 */
class AgentInkHubFacade @Throws(Throwable::class) constructor(
    baseUrl: String,
    bearerToken: String? = null,
) {
    private val client = HubClient(HubConfig(baseUrl = baseUrl, bearerToken = bearerToken))

    @Throws(Throwable::class)
    suspend fun fetchStatus(): HubStatus = client.fetchStatus()

    @Throws(Throwable::class)
    suspend fun isLive(): Boolean = client.isLive()

    @Throws(Throwable::class)
    fun parseStatusJson(rawJson: String): HubStatus = AgentInkJson.decodeFromString<HubStatus>(rawJson)

    @Throws(Throwable::class)
    fun close() {
        client.close()
    }
}
