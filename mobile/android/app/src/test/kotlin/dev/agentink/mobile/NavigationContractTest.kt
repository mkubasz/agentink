package dev.agentink.mobile

import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assume.assumeTrue
import org.junit.Test

/**
 * The native navigation catalog must equal `contracts/navigation.json` (INK-64), the single source of the
 * tablet navigation model that the web UI is checked against on the Go side.
 */
class NavigationContractTest {
    private data class Entry(val id: String, val group: String, val shortcut: String, val pinned: Boolean)

    private val contract = File("../../../contracts/navigation.json")

    @Test
    fun catalogEqualsTheSharedNavigationContract() {
        assumeTrue("contracts/navigation.json is not in this checkout", contract.exists())
        val text = contract.readText()
        // One destination per line in the contract file; no JSON library is needed for this check.
        fun field(line: String, name: String) = Regex("\"$name\":\\s*\"([^\"]+)\"").find(line)?.groupValues?.get(1).orEmpty()
        val expected = text.substringAfter("\"destinations\"").lines()
            .filter { it.trimStart().startsWith("{\"id\"") }
            .map { line ->
                Entry(field(line, "id"), field(line, "group"), field(line, "shortcut"), line.contains("\"pinnedFooter\": true"))
            }
        assertEquals(10, expected.size)

        val actual = buildAgentInkDestinations(0, 0, 0, 0).map {
            Entry(it.id, it.group.id, it.shortcutHint.orEmpty(), it.pinnedFooter)
        }
        assertEquals(expected, actual)
    }
}
