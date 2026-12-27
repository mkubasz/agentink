package dev.agentink.mobile

import dev.agentink.shared.AgentInkJson
import dev.agentink.shared.HubStatus
import java.io.File
import kotlinx.serialization.decodeFromString
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test

/**
 * Decodes the fixtures shared with the Go contract tests (`contracts/examples`, INK-64): a schema or field change
 * on the hub side breaks both suites.
 */
class HubContractFixtureTest {
    private val status = File("../../../contracts/examples/hub-status/status.json")

    @Test
    fun decodesTheSharedHubStatusFixture() {
        assumeTrue("contracts/examples/hub-status is not in this checkout", status.exists())
        val decoded = AgentInkJson.decodeFromString<HubStatus>(status.readText())
        assertEquals("f107349", decoded.version)
        assertEquals(3, decoded.projects)
        assertEquals(2, decoded.openQuestions)
        assertTrue(decoded.agentLaunchEnabled)
        assertEquals("agy", decoded.agentProfiles.single().id)
    }
}
