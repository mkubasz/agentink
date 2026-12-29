package dev.agentink.mobile.ui.components

import androidx.annotation.DrawableRes
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.VerticalDivider
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

@Immutable
data class TabletNavGroup(
    val id: String,
    val title: String,
)

@Immutable
data class TabletNavDestination(
    val id: String,
    val label: String,
    val shortLabel: String = label,
    val group: TabletNavGroup,
    @DrawableRes val iconRes: Int,
    val badgeCount: Int = 0,
    val pinnedFooter: Boolean = false,
    val shortcutHint: String? = null,
)

/**
 * Compact vertical tablet navigation rail (`~92dp`, font-scale aware) adapted from
 * `unbrainrot-app` (`TabletNavigationRail`) + AgentInk `.rpg-rail`:
 * - Botanical sprig at top + optional drawer expand toggle
 * - Dotted separators between logical groups
 * - Sage active surface + 3dp moss indicator bar on the outer edge
 * - Pinned footer (Settings) always reachable without scrolling
 */
@Composable
fun TabletNavigationRail(
    destinations: List<TabletNavDestination>,
    selectedId: String,
    onSelect: (TabletNavDestination) -> Unit,
    dockSide: TabletDockSide = TabletDockSide.Left,
    onToggleDrawer: (() -> Unit)? = null,
    modifier: Modifier = Modifier,
) {
    val fontScale = LocalDensity.current.fontScale.coerceIn(1f, 1.5f)
    val railWidth = 92.dp * fontScale
    val colors = MaterialTheme.colorScheme
    val mainDestinations = destinations.filterNot { it.pinnedFooter }
    val footerDestinations = destinations.filter { it.pinnedFooter }
    val grouped = groupByOrder(mainDestinations)

    Row(modifier = modifier.fillMaxHeight().testTag("tablet-nav-rail")) {
        if (dockSide == TabletDockSide.Right) {
            VerticalDivider(thickness = 1.dp, color = colors.outlineVariant)
        }
        Surface(
            modifier = Modifier.width(railWidth).fillMaxHeight(),
            color = colors.surfaceContainer,
            contentColor = colors.onSurface,
            shadowElevation = 0.dp,
        ) {
            Column(
                modifier = Modifier.fillMaxHeight().padding(horizontal = 8.dp, vertical = 10.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                AgentInkIllustration(
                    drawableRes = R.drawable.ic_agentink_sprig,
                    contentDescription = "AgentInk",
                    modifier = Modifier.size(width = 62.dp, height = 16.dp),
                )
                if (onToggleDrawer != null) {
                    Spacer(Modifier.height(4.dp))
                    IconButton(
                        onClick = onToggleDrawer,
                        modifier = Modifier.size(48.dp).testTag("nav-toggle-drawer"),
                    ) {
                        Icon(
                            painter = painterResource(R.drawable.ic_ui_drawer_toggle),
                            contentDescription = "Rozwiń menu boczne",
                            tint = colors.onSurfaceVariant,
                            modifier = Modifier.size(20.dp),
                        )
                    }
                } else {
                    Spacer(Modifier.height(12.dp))
                }

                Column(
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxWidth()
                        .verticalScroll(rememberScrollState())
                        .selectableGroup(),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    grouped.forEachIndexed { groupIndex, (_, items) ->
                        if (groupIndex > 0) {
                            DottedRule(modifier = Modifier.padding(vertical = 2.dp, horizontal = 6.dp))
                        }
                        items.forEach { destination ->
                            CompactRailItem(
                                destination = destination,
                                selected = destination.id == selectedId,
                                dockSide = dockSide,
                                onSelect = { onSelect(destination) },
                            )
                        }
                    }
                }

                if (footerDestinations.isNotEmpty()) {
                    HorizontalDivider(
                        modifier = Modifier.padding(vertical = 6.dp),
                        thickness = 1.dp,
                        color = colors.outlineVariant,
                    )
                    Column(
                        modifier = Modifier.fillMaxWidth().selectableGroup(),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        footerDestinations.forEach { destination ->
                            CompactRailItem(
                                destination = destination,
                                selected = destination.id == selectedId,
                                dockSide = dockSide,
                                onSelect = { onSelect(destination) },
                            )
                        }
                    }
                }
            }
        }
        if (dockSide == TabletDockSide.Left) {
            VerticalDivider(thickness = 1.dp, color = colors.outlineVariant)
        }
    }
}

@Composable
private fun CompactRailItem(
    destination: TabletNavDestination,
    selected: Boolean,
    dockSide: TabletDockSide,
    onSelect: () -> Unit,
) {
    val colors = MaterialTheme.colorScheme
    val shape = MaterialTheme.shapes.medium
    val isMono = LocalAgentInkColors.current.isMonochrome
    val indicatorAlignment = if (dockSide == TabletDockSide.Left) Alignment.CenterStart else Alignment.CenterEnd

    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .selectable(selected = selected, role = Role.Tab, onClick = onSelect)
            .testTag("nav-item-${destination.id}"),
        shape = shape,
        color = if (selected) colors.secondaryContainer else colors.surfaceContainer,
        contentColor = if (selected) colors.onSecondaryContainer else colors.onSurface,
        border = if (selected && isMono) BorderStroke(1.dp, colors.primary) else null,
        shadowElevation = 0.dp,
    ) {
        Box(modifier = Modifier.fillMaxWidth().heightIn(min = 54.dp)) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 4.dp, vertical = 5.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(2.dp, Alignment.CenterVertically),
            ) {
                AgentInkIllustration(
                    drawableRes = destination.iconRes,
                    contentDescription = null,
                    modifier = Modifier.size(24.dp),
                )
                Text(
                    text = destination.shortLabel,
                    style = MaterialTheme.typography.labelSmall,
                    textAlign = TextAlign.Center,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            if (selected) {
                Box(
                    modifier = Modifier
                        .align(indicatorAlignment)
                        .width(3.dp)
                        .height(26.dp)
                        .background(colors.primary, RoundedCornerShape(2.dp)),
                )
            }
            if (destination.badgeCount > 0) {
                NavCountBadge(
                    count = destination.badgeCount,
                    selected = selected,
                    modifier = Modifier.align(Alignment.TopEnd).padding(top = 4.dp, end = 4.dp),
                )
            }
        }
    }
}

/**
 * Expanded permanent tablet navigation drawer (`~236dp`, Material 3 Large >= 1200dp default
 * or manually toggled on 7"–11" tablets) with herbarium group headings, full labels,
 * inline badges, and keyboard shortcut hints.
 */
@Composable
fun TabletNavigationDrawer(
    destinations: List<TabletNavDestination>,
    selectedId: String,
    onSelect: (TabletNavDestination) -> Unit,
    dockSide: TabletDockSide = TabletDockSide.Left,
    onToggleDrawer: (() -> Unit)? = null,
    modifier: Modifier = Modifier,
) {
    val fontScale = LocalDensity.current.fontScale.coerceIn(1f, 1.4f)
    val drawerWidth = 236.dp * fontScale
    val colors = MaterialTheme.colorScheme
    val mainDestinations = destinations.filterNot { it.pinnedFooter }
    val footerDestinations = destinations.filter { it.pinnedFooter }
    val grouped = groupByOrder(mainDestinations)

    Row(modifier = modifier.fillMaxHeight().testTag("tablet-nav-drawer")) {
        if (dockSide == TabletDockSide.Right) {
            VerticalDivider(thickness = 1.dp, color = colors.outlineVariant)
        }
        Surface(
            modifier = Modifier.width(drawerWidth).fillMaxHeight(),
            color = colors.surfaceContainer,
            contentColor = colors.onSurface,
            shadowElevation = 0.dp,
        ) {
            Column(modifier = Modifier.fillMaxHeight().padding(horizontal = 12.dp, vertical = 12.dp)) {
                Row(
                    modifier = Modifier.fillMaxWidth().padding(bottom = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        AgentInkIllustration(
                            drawableRes = R.drawable.ic_agentink_sprig,
                            contentDescription = null,
                            modifier = Modifier.size(width = 52.dp, height = 14.dp),
                        )
                        Text(
                            text = "AgentInk",
                            style = MaterialTheme.typography.titleMedium,
                            color = colors.onSurface,
                        )
                    }
                    if (onToggleDrawer != null) {
                        IconButton(
                            onClick = onToggleDrawer,
                            modifier = Modifier.size(48.dp).testTag("nav-toggle-drawer"),
                        ) {
                            Icon(
                                painter = painterResource(R.drawable.ic_ui_drawer_toggle),
                                contentDescription = "Zwiń do wąskiego paska",
                                tint = colors.onSurfaceVariant,
                                modifier = Modifier.size(20.dp),
                            )
                        }
                    }
                }

                DottedRule(modifier = Modifier.padding(bottom = 8.dp))

                Column(
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxWidth()
                        .verticalScroll(rememberScrollState())
                        .selectableGroup(),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    grouped.forEachIndexed { groupIndex, (group, items) ->
                        if (groupIndex > 0) {
                            DottedRule(modifier = Modifier.padding(vertical = 8.dp))
                        }
                        Text(
                            text = group.title.uppercase(),
                            style = MaterialTheme.typography.labelSmall,
                            color = colors.onSurfaceVariant,
                            modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                        )
                        items.forEach { destination ->
                            ExpandedDrawerItem(
                                destination = destination,
                                selected = destination.id == selectedId,
                                dockSide = dockSide,
                                onSelect = { onSelect(destination) },
                            )
                        }
                    }
                }

                if (footerDestinations.isNotEmpty()) {
                    HorizontalDivider(
                        modifier = Modifier.padding(vertical = 8.dp),
                        thickness = 1.dp,
                        color = colors.outlineVariant,
                    )
                    Column(
                        modifier = Modifier.fillMaxWidth().selectableGroup(),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        footerDestinations.forEach { destination ->
                            ExpandedDrawerItem(
                                destination = destination,
                                selected = destination.id == selectedId,
                                dockSide = dockSide,
                                onSelect = { onSelect(destination) },
                            )
                        }
                    }
                }
            }
        }
        if (dockSide == TabletDockSide.Left) {
            VerticalDivider(thickness = 1.dp, color = colors.outlineVariant)
        }
    }
}

@Composable
private fun ExpandedDrawerItem(
    destination: TabletNavDestination,
    selected: Boolean,
    dockSide: TabletDockSide,
    onSelect: () -> Unit,
) {
    val colors = MaterialTheme.colorScheme
    val shape = MaterialTheme.shapes.medium
    val isMono = LocalAgentInkColors.current.isMonochrome
    val indicatorAlignment = if (dockSide == TabletDockSide.Left) Alignment.CenterStart else Alignment.CenterEnd

    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .selectable(selected = selected, role = Role.Tab, onClick = onSelect)
            .testTag("nav-item-${destination.id}"),
        shape = shape,
        color = if (selected) colors.secondaryContainer else colors.surfaceContainer,
        contentColor = if (selected) colors.onSecondaryContainer else colors.onSurface,
        border = if (selected && isMono) BorderStroke(1.dp, colors.primary) else null,
        shadowElevation = 0.dp,
    ) {
        Box(modifier = Modifier.fillMaxWidth().heightIn(min = 50.dp)) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                AgentInkIllustration(
                    drawableRes = destination.iconRes,
                    contentDescription = null,
                    modifier = Modifier.size(24.dp),
                )
                Text(
                    text = destination.label,
                    style = MaterialTheme.typography.labelLarge,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                if (destination.badgeCount > 0) {
                    NavCountBadge(count = destination.badgeCount, selected = selected)
                } else if (destination.shortcutHint != null) {
                    Text(
                        text = destination.shortcutHint,
                        style = MaterialTheme.typography.labelSmall,
                        color = colors.onSurfaceVariant,
                    )
                }
            }
            if (selected) {
                Box(
                    modifier = Modifier
                        .align(indicatorAlignment)
                        .width(3.dp)
                        .height(24.dp)
                        .background(colors.primary, RoundedCornerShape(2.dp)),
                )
            }
        }
    }
}

@Composable
private fun NavCountBadge(
    count: Int,
    selected: Boolean,
    modifier: Modifier = Modifier,
) {
    val colors = MaterialTheme.colorScheme
    val text = if (count > 99) "99+" else count.toString()
    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(9999.dp),
        color = if (selected) colors.primary else colors.error,
        contentColor = if (selected) colors.onPrimary else colors.onError,
        shadowElevation = 0.dp,
    ) {
        Text(
            text = text,
            style = MaterialTheme.typography.labelSmall,
            modifier = Modifier.padding(horizontal = 6.dp, vertical = 1.dp),
        )
    }
}

/**
 * Edge handle shown when Zen Mode tucks the navigation rail/drawer away
 * (adapted from `unbrainrot-app`'s `RailGrip`).
 */
@Composable
fun ZenRailGrip(
    onOpen: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = MaterialTheme.colorScheme
    Surface(
        onClick = onOpen,
        modifier = modifier
            .size(width = 28.dp, height = 88.dp)
            .testTag("zen-rail-grip")
            .semantics {
                contentDescription = "Pokaż nawigację"
                role = Role.Button
                onClick {
                    onOpen()
                    true
                }
            },
        color = colors.surfaceContainer.copy(alpha = 0.92f),
        shape = RoundedCornerShape(8.dp),
        border = BorderStroke(1.dp, colors.outlineVariant),
        shadowElevation = 0.dp,
    ) {
        Box(contentAlignment = Alignment.Center) {
            Box(
                modifier = Modifier
                    .size(width = 4.dp, height = 38.dp)
                    .background(colors.outline, RoundedCornerShape(2.dp)),
            )
        }
    }
}

private fun groupByOrder(
    destinations: List<TabletNavDestination>,
): List<Pair<TabletNavGroup, List<TabletNavDestination>>> {
    val result = linkedMapOf<TabletNavGroup, MutableList<TabletNavDestination>>()
    for (item in destinations) {
        result.getOrPut(item.group) { mutableListOf() }.add(item)
    }
    return result.entries.map { it.key to it.value }
}
