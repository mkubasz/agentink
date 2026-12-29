package dev.agentink.mobile

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.unit.dp
import dev.agentink.mobile.providers.core.DeviceProfile
import dev.agentink.mobile.ui.components.AdaptiveTwoPane
import dev.agentink.mobile.ui.components.AgentInkAppearance
import dev.agentink.mobile.ui.components.DottedRule
import dev.agentink.mobile.ui.components.HerbariumCard
import dev.agentink.mobile.ui.components.HubStatusCard
import dev.agentink.mobile.ui.components.LocalAgentInkColors
import dev.agentink.mobile.ui.components.PillTone
import dev.agentink.mobile.ui.components.R as ComponentsR
import dev.agentink.mobile.ui.components.SectionHeading
import dev.agentink.mobile.ui.components.StatusPill
import dev.agentink.mobile.ui.components.TabletDockSide
import dev.agentink.mobile.ui.components.TabletNavigationState
import dev.agentink.mobile.ui.components.TabletWindowClass

@Immutable
data class DraftDecisionOption(
    val key: String,
    val label: String,
    val why: String,
    val recommended: Boolean = false,
)

@Immutable
data class DraftDecision(
    val id: String,
    val specId: String,
    val project: String,
    val title: String,
    val summary: String,
    val critical: Boolean = false,
    val options: List<DraftDecisionOption>,
    val confirmedKey: String? = null,
)

@Immutable
data class DraftSpecCard(
    val id: String,
    val stage: String,
    val status: String,
    val progress: String,
    val title: String,
    val summary: String,
    val adr: String,
)

@Immutable
data class DraftMission(
    val id: String,
    val project: String,
    val specId: String,
    val title: String,
    val status: String,
    val workflow: String,
    val latestEvent: String,
)

fun sampleDraftDecisions(): List<DraftDecision> = listOf(
    DraftDecision(
        id = "q-ink50-1",
        specId = "INK-50",
        project = "agentink",
        title = "Sposób przełączania między wąskim railem a szerokim panelem",
        summary = "Na tabletach 12\"–13,3\" (≥1200dp) menu otwiera się jako stały panel boczny z nagłówkami grup, a przycisk w nagłówku pozwala je zwinąć do wąskiego raila.",
        options = listOf(
            DraftDecisionOption(
                key = "A",
                label = "Zapamiętuj ręczne zwinięcie osobno dla orientacji pionowej i poziomej",
                why = "Na Boox Tab X C pozwala trzymać pełny panel w poziomie i wąski rail w pionie.",
                recommended = true,
            ),
            DraftDecisionOption(
                key = "B",
                label = "Jedno globalne ustawienie dla obu orientacji",
                why = "Prostszy model mentalny — zawsze taka sama szerokość paska.",
            ),
        ),
    ),
    DraftDecision(
        id = "q-ink49-2",
        specId = "INK-49",
        project = "agentink",
        title = "Adres domyślny huba przy pierwszym uruchomieniu na tablecie",
        summary = "Klient KMP łączy się z inkd wyłącznie po HTTP (/v1/status, /healthz/live). W sieci domowej lub Tailscale adres bywa inny niż 127.0.0.1.",
        critical = true,
        options = listOf(
            DraftDecisionOption(
                key = "A",
                label = "Parowanie kodem QR z panelu WWW + ręczny URL zapasowy",
                why = "Zero ręcznego przepisywania adresu IP na czytniku e-ink.",
                recommended = true,
            ),
            DraftDecisionOption(
                key = "B",
                label = "Ręczny formularz URL w Ustawieniach",
                why = "Minimalny start bez aparatu i skanera QR.",
            ),
        ),
    ),
    DraftDecision(
        id = "q-ink45-3",
        specId = "INK-45",
        project = "agentink",
        title = "Gęstość kart na Tablicy speców na tablecie 7\"–8\"",
        summary = "W układzie jednokolumnowym (600–839dp) każda karta speca może pokazywać skrócony opis albo sam tytuł, etap i pasek postępu.",
        options = listOf(
            DraftDecisionOption(
                key = "A",
                label = "Kompaktowy wiersz z tytułem, etapem i licznikiem zadań",
                why = "Mieści więcej speców bez przewijania na 7\" ekranie.",
                recommended = true,
            ),
            DraftDecisionOption(
                key = "B",
                label = "Rozszerzona karta z podsumowaniem 2-wierszowym",
                why = "Więcej kontekstu od razu bez otwierania panelu szczegółów.",
            ),
        ),
    ),
)

fun sampleDraftSpecs(): List<DraftSpecCard> = listOf(
    DraftSpecCard(
        id = "INK-50",
        stage = "Developer",
        status = "doing",
        progress = "4/6",
        title = "Tablet navigation menu and adaptive shell draft (>= 7\")",
        summary = "Material 3 Adaptive rail + expandable drawer, Zen edge grip, Light/Night/E-Ink Monochrome themes, and 1/2-pane workspace drafts.",
        adr = "ADR 0044",
    ),
    DraftSpecCard(
        id = "INK-49",
        stage = "QA",
        status = "doing",
        progress = "6/6",
        title = "Kotlin Multiplatform, Android, and iOS client foundation",
        summary = "Unified Gradle 9.9.2 workspace, KMP :shared Ktor client, Android :providers:* seam, and modular iPad SwiftPM package.",
        adr = "ADR 0043",
    ),
    DraftSpecCard(
        id = "INK-48",
        stage = "Developer",
        status = "doing",
        progress = "2/5",
        title = "World Map empire view and Campaigns tab",
        summary = "Shows project settlements on the empire map and splits campaigns into their own dedicated view.",
        adr = "ADR 0030",
    ),
    DraftSpecCard(
        id = "INK-41",
        stage = "QA",
        status = "doing",
        progress = "10/10",
        title = "Settings view with anchor rail and auto-save",
        summary = "Routable settings view with section rail, search filter, and inline status line.",
        adr = "ADR 0026",
    ),
)

fun sampleDraftMissions(): List<DraftMission> = listOf(
    DraftMission(
        id = "01MAM1QQ",
        project = "agentink",
        specId = "INK-50",
        title = "Draft menu tabletowego (≥7\") w stylu Leśnego zielnika",
        status = "running",
        workflow = "spec-flow-lean",
        latestEvent = "Budowanie adaptacyjnych komponentów :ui:components i :androidApp",
    ),
    DraftMission(
        id = "01MAL9K4",
        project = "agentink",
        specId = "INK-49",
        title = "Fundament KMP + Android + iOS z unbrainrot-app",
        status = "verified",
        workflow = "spec-flow-lean",
        latestEvent = "G1–G4 zielone (mobile-shared-test, mobile-android-test, mobile-ios-test, gate)",
    ),
    DraftMission(
        id = "01MAK2P8",
        project = "unbrainrot-app",
        specId = "UB-17",
        title = "Menu paska macOS w stylu zen",
        status = "paused",
        workflow = "spec-flow",
        latestEvent = "Oczekuje na kolejną rundę recenzji",
    ),
)

@Composable
fun InboxDraftView(
    navState: TabletNavigationState,
    decisions: List<DraftDecision>,
    onConfirmDecision: (decisionId: String, optionKey: String) -> Unit,
    modifier: Modifier = Modifier,
) {
    var selectedId by remember(decisions) { mutableStateOf(decisions.firstOrNull()?.id) }
    var showDetailOnMedium by remember { mutableStateOf(false) }
    val selectedDecision = decisions.firstOrNull { it.id == selectedId } ?: decisions.firstOrNull()

    AdaptiveTwoPane(
        windowClass = navState.windowClass,
        showDetailOnMedium = showDetailOnMedium,
        onBackFromDetail = { showDetailOnMedium = false },
        modifier = modifier.testTag("view-inbox"),
        listPane = {
            Column(
                modifier = Modifier
                    .fillMaxSize()
                    .verticalScroll(rememberScrollState())
                    .padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                SectionHeading(
                    title = "Otwarte decyzje",
                    subtitle = "Pytania z ink ask gotowe do zatwierdzenia na tablecie",
                    trailing = {
                        val openCount = decisions.count { it.confirmedKey == null }
                        StatusPill(
                            text = "$openCount otwarte",
                            tone = if (openCount > 0) PillTone.Attention else PillTone.Sage,
                        )
                    },
                )
                decisions.forEach { decision ->
                    val isSelected = decision.id == selectedDecision?.id
                    val extended = LocalAgentInkColors.current
                    val colors = MaterialTheme.colorScheme
                    val cardBg = when {
                        isSelected -> colors.secondaryContainer.copy(alpha = 0.55f)
                        decision.critical && decision.confirmedKey == null -> extended.attention
                        else -> colors.surfaceContainerLow
                    }
                    val cardBorder = when {
                        isSelected -> colors.primary
                        decision.critical && decision.confirmedKey == null -> extended.attentionBorder
                        else -> colors.outlineVariant
                    }
                    HerbariumCard(
                        modifier = Modifier.fillMaxWidth().testTag("inbox-card-${decision.id}"),
                        containerColor = cardBg,
                        borderColor = cardBorder,
                        onClick = {
                            selectedId = decision.id
                            showDetailOnMedium = true
                        },
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                text = decision.title,
                                style = MaterialTheme.typography.titleMedium,
                                modifier = Modifier.weight(1f),
                            )
                            Icon(
                                painter = painterResource(ComponentsR.drawable.ic_ui_chevron_right),
                                contentDescription = null,
                                tint = colors.onSurfaceVariant,
                                modifier = Modifier.size(18.dp),
                            )
                        }
                        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            StatusPill(text = decision.specId, tone = PillTone.Neutral)
                            if (decision.confirmedKey != null) {
                                StatusPill(text = "Wybrano: ${decision.confirmedKey}", tone = PillTone.Sage)
                            } else if (decision.critical) {
                                StatusPill(text = "Krytyczne", tone = PillTone.Destructive)
                            } else {
                                StatusPill(text = "Czeka na decyzję", tone = PillTone.Attention)
                            }
                        }
                    }
                }
            }
        },
        detailPane = {
            if (selectedDecision != null) {
                InboxDecisionDetail(
                    decision = selectedDecision,
                    onConfirm = { key -> onConfirmDecision(selectedDecision.id, key) },
                )
            }
        },
    )
}

@Composable
private fun InboxDecisionDetail(
    decision: DraftDecision,
    onConfirm: (String) -> Unit,
) {
    val colors = MaterialTheme.colorScheme
    val extended = LocalAgentInkColors.current
    var pickedKey by remember(decision.id, decision.confirmedKey) {
        mutableStateOf(
            decision.confirmedKey
                ?: decision.options.firstOrNull { it.recommended }?.key
                ?: decision.options.firstOrNull()?.key.orEmpty(),
        )
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(20.dp),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Text(
            text = decision.title,
            style = MaterialTheme.typography.headlineMedium,
            color = colors.onSurface,
        )
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            StatusPill(text = decision.specId, tone = PillTone.Neutral)
            StatusPill(text = decision.project, tone = PillTone.Neutral)
            if (decision.confirmedKey != null) {
                StatusPill(text = "Potwierdzono: ${decision.confirmedKey}", tone = PillTone.Sage)
            } else if (decision.critical) {
                StatusPill(text = "Wymaga stempla / potwierdzenia", tone = PillTone.Attention)
            }
        }
        Text(
            text = decision.summary,
            style = MaterialTheme.typography.bodyLarge,
            color = colors.onSurfaceVariant,
        )
        DottedRule()

        decision.options.forEach { option ->
            val selected = option.key == pickedKey
            HerbariumCard(
                modifier = Modifier.fillMaxWidth().testTag("decision-option-${option.key}"),
                containerColor = if (selected) colors.secondaryContainer.copy(alpha = 0.45f) else colors.surfaceContainerLow,
                borderColor = if (selected) colors.primary else colors.outlineVariant,
                onClick = { pickedKey = option.key },
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = "${option.key}. ${option.label}",
                        style = MaterialTheme.typography.titleMedium,
                        modifier = Modifier.weight(1f),
                    )
                    if (option.recommended) {
                        StatusPill(text = "Rekomendacja", tone = PillTone.Sage)
                    }
                }
                Text(
                    text = option.why,
                    style = MaterialTheme.typography.bodyMedium,
                    color = colors.onSurfaceVariant,
                )
            }
        }

        Row(
            modifier = Modifier.fillMaxWidth().padding(top = 4.dp),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = if (decision.confirmedKey != null) {
                    "Zapisano odpowiedź ${decision.confirmedKey} (draft lokalny)"
                } else {
                    "Wybrana opcja: $pickedKey"
                },
                style = MaterialTheme.typography.bodySmall,
                color = if (decision.critical) extended.attentionBorder else colors.onSurfaceVariant,
            )
            Button(
                onClick = { onConfirm(pickedKey) },
                modifier = Modifier.heightIn(min = 48.dp).testTag("inbox-confirm-btn"),
                shape = MaterialTheme.shapes.small,
                colors = ButtonDefaults.buttonColors(
                    containerColor = colors.primary,
                    contentColor = colors.onPrimary,
                ),
            ) {
                Text(
                    text = if (decision.confirmedKey == pickedKey) "Zatwierdzono" else "Potwierdź wybór $pickedKey",
                    style = MaterialTheme.typography.labelLarge,
                )
            }
        }
    }
}

@Composable
fun BoardDraftView(
    navState: TabletNavigationState,
    specs: List<DraftSpecCard>,
    modifier: Modifier = Modifier,
) {
    var selectedId by remember(specs) { mutableStateOf(specs.firstOrNull()?.id) }
    var showDetailOnMedium by remember { mutableStateOf(false) }
    val selected = specs.firstOrNull { it.id == selectedId } ?: specs.firstOrNull()

    AdaptiveTwoPane(
        windowClass = navState.windowClass,
        showDetailOnMedium = showDetailOnMedium,
        onBackFromDetail = { showDetailOnMedium = false },
        modifier = modifier.testTag("view-board"),
        listPane = {
            Column(
                modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                SectionHeading(
                    title = "Tablica speców",
                    subtitle = "Aktywne karty na ścieżce spec-flow",
                    trailing = { StatusPill(text = "${specs.size} kart", tone = PillTone.Neutral) },
                )
                specs.forEach { card ->
                    val isSelected = card.id == selected?.id
                    HerbariumCard(
                        modifier = Modifier.fillMaxWidth(),
                        containerColor = if (isSelected) MaterialTheme.colorScheme.secondaryContainer.copy(alpha = 0.45f) else MaterialTheme.colorScheme.surfaceContainerLow,
                        borderColor = if (isSelected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.outlineVariant,
                        onClick = {
                            selectedId = card.id
                            showDetailOnMedium = true
                        },
                    ) {
                        Text(text = "${card.id} · ${card.title}", style = MaterialTheme.typography.titleMedium)
                        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            StatusPill(text = card.stage, tone = PillTone.Sage)
                            StatusPill(text = card.progress, tone = PillTone.Neutral)
                            StatusPill(text = card.adr, tone = PillTone.Agent)
                        }
                    }
                }
            }
        },
        detailPane = {
            if (selected != null) {
                Column(
                    modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(20.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Text(text = "${selected.id} — ${selected.title}", style = MaterialTheme.typography.headlineMedium)
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        StatusPill(text = "${selected.stage} / ${selected.status}", tone = PillTone.Sage)
                        StatusPill(text = "Zadania ${selected.progress}", tone = PillTone.Neutral)
                        StatusPill(text = selected.adr, tone = PillTone.Agent)
                    }
                    DottedRule()
                    Text(text = selected.summary, style = MaterialTheme.typography.bodyLarge)
                    HubStatusCard(
                        title = "Bramki weryfikacji",
                        subtitle = "G1 mobile-android-test · G2 mobile-check · G3 gate — synchronizowane przez ink spec",
                    )
                }
            }
        },
    )
}

@Composable
fun MissionsDraftView(
    navState: TabletNavigationState,
    missions: List<DraftMission>,
    modifier: Modifier = Modifier,
) {
    var selectedId by remember(missions) { mutableStateOf(missions.firstOrNull()?.id) }
    var showDetailOnMedium by remember { mutableStateOf(false) }
    val selected = missions.firstOrNull { it.id == selectedId } ?: missions.firstOrNull()

    AdaptiveTwoPane(
        windowClass = navState.windowClass,
        showDetailOnMedium = showDetailOnMedium,
        onBackFromDetail = { showDetailOnMedium = false },
        modifier = modifier.testTag("view-missions"),
        listPane = {
            Column(
                modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                SectionHeading(
                    title = "Misje agentów",
                    subtitle = "Podgląd uruchomionych i zweryfikowanych misji Garrison / Rex",
                )
                missions.forEach { mission ->
                    val isSelected = mission.id == selected?.id
                    HerbariumCard(
                        modifier = Modifier.fillMaxWidth(),
                        containerColor = if (isSelected) MaterialTheme.colorScheme.secondaryContainer.copy(alpha = 0.45f) else MaterialTheme.colorScheme.surfaceContainerLow,
                        borderColor = if (isSelected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.outlineVariant,
                        onClick = {
                            selectedId = mission.id
                            showDetailOnMedium = true
                        },
                    ) {
                        Text(text = mission.title, style = MaterialTheme.typography.titleMedium)
                        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            StatusPill(
                                text = mission.status,
                                tone = if (mission.status == "running") PillTone.Moss else PillTone.Sage,
                            )
                            StatusPill(text = mission.specId, tone = PillTone.Neutral)
                            StatusPill(text = mission.project, tone = PillTone.Neutral)
                        }
                    }
                }
            }
        },
        detailPane = {
            if (selected != null) {
                Column(
                    modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(20.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Text(text = selected.title, style = MaterialTheme.typography.headlineMedium)
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        StatusPill(text = "ID ${selected.id}", tone = PillTone.Neutral)
                        StatusPill(text = selected.workflow, tone = PillTone.Agent)
                        StatusPill(text = selected.status, tone = PillTone.Sage)
                    }
                    DottedRule()
                    HerbariumCard(modifier = Modifier.fillMaxWidth()) {
                        Text(text = "Ostatnia aktywność", style = MaterialTheme.typography.titleMedium)
                        Text(text = selected.latestEvent, style = MaterialTheme.typography.bodyLarge)
                    }
                }
            }
        },
    )
}

@Composable
fun OverviewDraftView(
    destinationId: AgentInkDestinationId,
    title: String,
    subtitle: String,
    highlights: List<Pair<String, String>>,
    modifier: Modifier = Modifier,
) {
    Column(
        modifier = modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(20.dp)
            .testTag("view-${destinationId.id}"),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        SectionHeading(title = title, subtitle = subtitle)
        highlights.forEach { (cardTitle, cardBody) ->
            HerbariumCard(modifier = Modifier.fillMaxWidth()) {
                Text(text = cardTitle, style = MaterialTheme.typography.titleMedium)
                Text(
                    text = cardBody,
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun SettingsDraftView(
    navState: TabletNavigationState,
    appearance: AgentInkAppearance,
    onAppearanceChange: (AgentInkAppearance) -> Unit,
    dockSide: TabletDockSide,
    onDockSideChange: (TabletDockSide) -> Unit,
    drawerOverride: Boolean?,
    onDrawerOverrideChange: (Boolean?) -> Unit,
    hubBaseUrl: String,
    profile: DeviceProfile,
    modifier: Modifier = Modifier,
) {
    Column(
        modifier = modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(20.dp)
            .testTag("view-settings"),
        verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        SectionHeading(
            title = "Ustawienia tabletu",
            subtitle = "Tryb czytnika e-ink, ergonomia paska nawigacji (≥7\") oraz połączenie z hubem inkd",
        )

        HerbariumCard(modifier = Modifier.fillMaxWidth()) {
            Text(text = "Wygląd i tryb E-Ink", style = MaterialTheme.typography.titleLarge)
            Text(
                text = "Domyślnie jasny pergamin „Leśny zielnik” lub płaski tryb monochromatyczny na BOOX (bez cieni, czysty kontrast).",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                ChoiceChipButton(
                    label = "Jasny pergamin",
                    selected = appearance == AgentInkAppearance.Light,
                    onClick = { onAppearanceChange(AgentInkAppearance.Light) },
                    modifier = Modifier.testTag("setting-theme-light"),
                )
                ChoiceChipButton(
                    label = "Wieczorny ciemny",
                    selected = appearance == AgentInkAppearance.Night,
                    onClick = { onAppearanceChange(AgentInkAppearance.Night) },
                    modifier = Modifier.testTag("setting-theme-night"),
                )
                ChoiceChipButton(
                    label = "E-Ink monochromatyczny",
                    selected = appearance == AgentInkAppearance.EInkMonochrome,
                    onClick = { onAppearanceChange(AgentInkAppearance.EInkMonochrome) },
                    modifier = Modifier.testTag("setting-theme-eink"),
                )
            }
        }

        HerbariumCard(modifier = Modifier.fillMaxWidth()) {
            Text(text = "Ergonomia tabletu (≥7\" / sw600dp+)", style = MaterialTheme.typography.titleLarge)
            Text(
                text = "Aktywna klasa okna: ${navState.windowClass.name} · tryb menu: ${navState.mode.name} · układ 2-panelowy: ${if (navState.windowClass.supportsTwoPane) "aktywny" else "1-panelowy (7\"–8\")"}",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            DottedRule()
            Text(text = "Strona paska nawigacji (dla pisania rysikiem)", style = MaterialTheme.typography.labelLarge)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                ChoiceChipButton(
                    label = "Lewa krawędź",
                    selected = dockSide == TabletDockSide.Left,
                    onClick = { onDockSideChange(TabletDockSide.Left) },
                    modifier = Modifier.testTag("setting-dock-left"),
                )
                ChoiceChipButton(
                    label = "Prawa krawędź",
                    selected = dockSide == TabletDockSide.Right,
                    onClick = { onDockSideChange(TabletDockSide.Right) },
                    modifier = Modifier.testTag("setting-dock-right"),
                )
            }
            Spacer(Modifier.height(4.dp))
            Text(text = "Szerokość menu bocznego", style = MaterialTheme.typography.labelLarge)
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                ChoiceChipButton(
                    label = "Auto (wg przekątnej)",
                    selected = drawerOverride == null,
                    onClick = { onDrawerOverrideChange(null) },
                    modifier = Modifier.testTag("setting-nav-auto"),
                )
                ChoiceChipButton(
                    label = "Zawsze wąski rail",
                    selected = drawerOverride == false,
                    onClick = { onDrawerOverrideChange(false) },
                    modifier = Modifier.testTag("setting-nav-rail"),
                )
                ChoiceChipButton(
                    label = "Rozwinięty panel",
                    selected = drawerOverride == true,
                    onClick = { onDrawerOverrideChange(true) },
                    modifier = Modifier.testTag("setting-nav-drawer"),
                )
            }
        }

        HubStatusCard(
            title = "Hub inkd (KMP :shared)",
            subtitle = "$hubBaseUrl · profil urządzenia: ${profile.name}",
            modifier = Modifier.fillMaxWidth(),
        )
    }
}

@Composable
fun EstateStewardDraftPanel(
    selectedProject: String,
    activeViewTitle: String,
    windowClass: TabletWindowClass,
    onClose: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val extended = LocalAgentInkColors.current
    val colors = MaterialTheme.colorScheme
    Column(
        modifier = modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = "Zarządca Włości",
                style = MaterialTheme.typography.titleLarge,
                color = extended.agent,
            )
            ChoiceChipButton(
                label = "Zamknij",
                selected = false,
                onClick = onClose,
                modifier = Modifier.testTag("steward-close-btn"),
            )
        }
        DottedRule(color = extended.agent.copy(alpha = 0.45f))
        StatusPill(text = "Kontekst: $selectedProject · $activeViewTitle", tone = PillTone.Agent)
        HerbariumCard(
            modifier = Modifier.fillMaxWidth(),
            containerColor = colors.surfaceContainerLow,
            borderColor = extended.agent.copy(alpha = 0.4f),
        ) {
            Text(text = "Podsumowanie tabletu", style = MaterialTheme.typography.titleMedium)
            Text(
                text = "Aktywny układ: ${windowClass.name}. Lawendowa strefa Zarządcy jest dokowana obok treści od 840dp (10\"+) i nakładana jako panel boczny na 7\"–8\".",
                style = MaterialTheme.typography.bodyMedium,
                color = colors.onSurfaceVariant,
            )
        }
    }
}

@Composable
private fun ChoiceChipButton(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = MaterialTheme.colorScheme
    Surface(
        onClick = onClick,
        modifier = modifier.heightIn(min = 44.dp),
        shape = MaterialTheme.shapes.small,
        color = if (selected) colors.secondaryContainer else colors.surfaceContainer,
        contentColor = if (selected) colors.onSecondaryContainer else colors.onSurface,
        border = BorderStroke(1.dp, if (selected) colors.primary else colors.outlineVariant),
        shadowElevation = 0.dp,
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(text = label, style = MaterialTheme.typography.labelMedium)
        }
    }
}
