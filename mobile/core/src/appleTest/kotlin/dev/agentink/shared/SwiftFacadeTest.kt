package dev.agentink.shared

import kotlin.test.Test
import kotlin.test.assertEquals

/** The Swift facade lives in `appleMain` (INK-64), so its test lives in `appleTest` and runs on macOS only. */
class SwiftFacadeTest {
    @Test
    fun swiftFacadeParsesStatusJson() {
        val facade = AgentInkHubFacade("http://127.0.0.1:8090")
        val parsed = facade.parseStatusJson("""{"version":"f107349","open_questions":2}""")
        facade.close()

        assertEquals("f107349", parsed.version)
        assertEquals(2, parsed.openQuestions)
    }
}
