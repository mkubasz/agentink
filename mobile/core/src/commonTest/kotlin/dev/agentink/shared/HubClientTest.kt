package dev.agentink.shared

import io.ktor.client.HttpClient
import io.ktor.client.engine.mock.MockEngine
import io.ktor.client.engine.mock.respond
import io.ktor.http.HttpHeaders
import io.ktor.http.HttpStatusCode
import io.ktor.http.headersOf
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class HubClientTest {
    private val sampleStatusJson = """
        {
          "version": "f107349",
          "data_dir": "/tmp/agentink",
          "render": "on",
          "webdav": "off",
          "http": "http://127.0.0.1:8090",
          "projects": 3,
          "open_questions": 2,
          "agent_launch_enabled": true,
          "max_active_missions": 16,
          "agent_profiles": [
            {
              "id": "agy",
              "label": "Antigravity CLI",
              "default_model": "gemini-4-neon-high",
              "default_effort": "high"
            }
          ]
        }
    """.trimIndent()

    @Test
    fun configNormalizesTrailingSlashAndValidatesScheme() {
        val cfg = HubConfig("  http://127.0.0.1:8090///  ")
        assertEquals("http://127.0.0.1:8090", cfg.normalizedBaseUrl)

        assertFailsWith<IllegalArgumentException> {
            HubConfig("ftp://127.0.0.1:8090")
        }
        assertFailsWith<IllegalArgumentException> {
            HubConfig("   ")
        }
    }

    @Test
    fun fetchStatusDecodesInkdPayloadAndSendsBearerHeader() = runTest {
        var seenAuthHeader: String? = null
        var seenPath: String? = null
        val engine = MockEngine { request ->
            seenAuthHeader = request.headers[HttpHeaders.Authorization]
            seenPath = request.url.encodedPath
            respond(
                content = sampleStatusJson,
                status = HttpStatusCode.OK,
                headers = headersOf(HttpHeaders.ContentType, "application/json"),
            )
        }
        val client = HubClient(
            config = HubConfig("http://127.0.0.1:8090/", bearerToken = "secret-token"),
            httpClient = HttpClient(engine),
        )

        val status = client.fetchStatus()
        client.close()

        assertEquals("/v1/status", seenPath)
        assertEquals("Bearer secret-token", seenAuthHeader)
        assertEquals("f107349", status.version)
        assertEquals(3, status.projects)
        assertEquals(2, status.openQuestions)
        assertTrue(status.agentLaunchEnabled)
        assertEquals("agy", status.agentProfiles.single().id)
    }

    @Test
    fun fetchStatusMapsApiErrorResponse() = runTest {
        val engine = MockEngine {
            respond(
                content = """{"error":"unauthorized","mission_id":"M-1"}""",
                status = HttpStatusCode.Unauthorized,
                headers = headersOf(HttpHeaders.ContentType, "application/json"),
            )
        }
        val client = HubClient(
            config = HubConfig("http://127.0.0.1:8090"),
            httpClient = HttpClient(engine),
        )

        val err = assertFailsWith<HubClientException> {
            client.fetchStatus()
        }
        client.close()

        assertEquals(401, err.statusCode)
        assertEquals("unauthorized", err.message)
        assertEquals("M-1", err.missionId)
    }

    @Test
    fun isLiveReflectsHealthzHttpStatus() = runTest {
        val okClient = HubClient(
            config = HubConfig("http://127.0.0.1:8090"),
            httpClient = HttpClient(MockEngine { respond("ok", HttpStatusCode.OK) }),
        )
        assertTrue(okClient.isLive())
        okClient.close()

        val downClient = HubClient(
            config = HubConfig("http://127.0.0.1:8090"),
            httpClient = HttpClient(MockEngine { respond("starting", HttpStatusCode.ServiceUnavailable) }),
        )
        assertFalse(downClient.isLive())
        downClient.close()
    }

    @Test
    fun isLiveSendsBearerHeaderWhenConfigured() = runTest {
        var seenAuthHeader: String? = null
        val engine = MockEngine { request ->
            seenAuthHeader = request.headers[HttpHeaders.Authorization]
            if (seenAuthHeader == "Bearer secret-token") {
                respond("ok", HttpStatusCode.OK)
            } else {
                respond("unauthorized", HttpStatusCode.Unauthorized)
            }
        }
        val client = HubClient(
            config = HubConfig("http://127.0.0.1:8090", bearerToken = "secret-token"),
            httpClient = HttpClient(engine),
        )

        assertTrue(client.isLive())
        client.close()
        assertEquals("Bearer secret-token", seenAuthHeader)
    }
}
