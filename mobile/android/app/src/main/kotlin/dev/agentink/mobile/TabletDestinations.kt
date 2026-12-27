package dev.agentink.mobile

import dev.agentink.mobile.ui.components.R as ComponentsR
import dev.agentink.mobile.ui.components.TabletNavDestination
import dev.agentink.mobile.ui.components.TabletNavGroup

enum class AgentInkDestinationId(val id: String) {
    Inbox("inbox"),
    Board("board"),
    Missions("missions"),
    Orders("orders"),
    Village("village"),
    World("world"),
    Scout("scout"),
    Knowledge("knowledge"),
    Plans("plans"),
    Settings("settings"),
}

object AgentInkNavGroups {
    val Work = TabletNavGroup(id = "work", title = "Praca")
    val Realm = TabletNavGroup(id = "realm", title = "Świat")
    val Resources = TabletNavGroup(id = "resources", title = "Zasoby")
    val System = TabletNavGroup(id = "system", title = "System")
}

/**
 * Tablet-work-first destination catalog (INK-57 Q2 = A):
 * Work (Inbox, Board, Missions, Orders) · Realm (Village, World Map) ·
 * Resources (Scout, Knowledge, Plans) · Pinned Footer (Settings).
 */
fun buildAgentInkDestinations(
    openInboxCount: Int,
    activeMissionsCount: Int,
    pendingOrdersCount: Int,
    activeScoutCount: Int,
): List<TabletNavDestination> = listOf(
    TabletNavDestination(
        id = AgentInkDestinationId.Inbox.id,
        label = "Inbox",
        shortLabel = "Inbox",
        group = AgentInkNavGroups.Work,
        iconRes = ComponentsR.drawable.ic_nav_inbox,
        badgeCount = openInboxCount,
        shortcutHint = "1",
    ),
    TabletNavDestination(
        id = AgentInkDestinationId.Board.id,
        label = "Tablica speców",
        shortLabel = "Tablica",
        group = AgentInkNavGroups.Work,
        iconRes = ComponentsR.drawable.ic_nav_board,
        shortcutHint = "2",
    ),
    TabletNavDestination(
        id = AgentInkDestinationId.Missions.id,
        label = "Misje",
        shortLabel = "Misje",
        group = AgentInkNavGroups.Work,
        iconRes = ComponentsR.drawable.ic_nav_missions,
        badgeCount = activeMissionsCount,
        shortcutHint = "3",
    ),
    TabletNavDestination(
        id = AgentInkDestinationId.Orders.id,
        label = "Rozkazy",
        shortLabel = "Rozkazy",
        group = AgentInkNavGroups.Work,
        iconRes = ComponentsR.drawable.ic_nav_orders,
        badgeCount = pendingOrdersCount,
        shortcutHint = "4",
    ),
    TabletNavDestination(
        id = AgentInkDestinationId.Village.id,
        label = "Wioska projektu",
        shortLabel = "Wioska",
        group = AgentInkNavGroups.Realm,
        iconRes = ComponentsR.drawable.ic_nav_village,
        shortcutHint = "5",
    ),
    TabletNavDestination(
        id = AgentInkDestinationId.World.id,
        label = "Mapa świata",
        shortLabel = "Mapa",
        group = AgentInkNavGroups.Realm,
        iconRes = ComponentsR.drawable.ic_nav_world,
        shortcutHint = "6",
    ),
    TabletNavDestination(
        id = AgentInkDestinationId.Scout.id,
        label = "Zwiad",
        shortLabel = "Zwiad",
        group = AgentInkNavGroups.Resources,
        iconRes = ComponentsR.drawable.ic_nav_scout,
        badgeCount = activeScoutCount,
        shortcutHint = "7",
    ),
    TabletNavDestination(
        id = AgentInkDestinationId.Knowledge.id,
        label = "Wiedza",
        shortLabel = "Wiedza",
        group = AgentInkNavGroups.Resources,
        iconRes = ComponentsR.drawable.ic_nav_knowledge,
        shortcutHint = "8",
    ),
    TabletNavDestination(
        id = AgentInkDestinationId.Plans.id,
        label = "Plany bazowe",
        shortLabel = "Plany",
        group = AgentInkNavGroups.Resources,
        iconRes = ComponentsR.drawable.ic_nav_plans,
        shortcutHint = "9",
    ),
    TabletNavDestination(
        id = AgentInkDestinationId.Settings.id,
        label = "Ustawienia",
        shortLabel = "Ustawienia",
        group = AgentInkNavGroups.System,
        iconRes = ComponentsR.drawable.ic_nav_settings,
        pinnedFooter = true,
        shortcutHint = ",",
    ),
)
