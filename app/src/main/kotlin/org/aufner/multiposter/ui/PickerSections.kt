package org.aufner.multiposter.ui

import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.TargetKind

/** Up to this many recipients fit on one screen: one plain list, no search, filters or headings. */
internal const val FEW_TARGETS = 8

/** One block of the recipient list; [kind] is null for the plain list and "Deine Auswahl". */
internal data class PickerSection(
    val id: String,
    val rows: List<TargetUiState>,
    val network: Network? = null,
    val kind: TargetKind? = null,
    val showNetwork: Boolean = false,
)

internal const val PLAIN_SECTION = "all"
internal const val PINNED_SECTION = "pinned"

internal fun ComposeUiState.hasManyTargets(): Boolean = !isLocked && targets.size > FEW_TARGETS

/**
 * The recipient list from top to bottom; every recipient appears once. Many recipients get "Deine Auswahl" on top and
 * one block per network and kind. Once a run has started only its recipients remain, failed ones first at the end.
 */
internal fun pickerSections(
    state: ComposeUiState,
    query: String = "",
    filter: TargetFilter = TargetFilter(),
): List<PickerSection> {
    val severalNetworks = state.targets.distinctBy { it.target.network }.size > 1
    val sections =
        when {
            state.isLocked -> listOf(PickerSection(PLAIN_SECTION, runRows(state), showNetwork = severalNetworks))
            state.hasManyTargets() -> groupedSections(state, query, filter, severalNetworks)
            else -> listOf(PickerSection(PLAIN_SECTION, state.targets, showNetwork = severalNetworks))
        }
    return sections.filter { it.rows.isNotEmpty() }
}

private fun runRows(state: ComposeUiState): List<TargetUiState> {
    val rows = state.selectedRows
    return if (state.isSending) rows else rows.sortedBy { it.status != TargetStatus.FAILED }
}

private fun groupedSections(
    state: ComposeUiState,
    query: String,
    filter: TargetFilter,
    severalNetworks: Boolean,
): List<PickerSection> {
    val narrowed = isNarrowed(query, filter)
    val visible = state.targets.filter { matchesTargetFilters(it, query, filter) }
    val (pinned, rest) = visible.partition { it.pinned && !narrowed }
    val profiles = rest.filter { it.target.kind == TargetKind.PROFILE }
    val blocks =
        state.messengers.flatMap { messenger ->
            listOf(TargetKind.GROUP, TargetKind.CHAT).map { kind ->
                PickerSection(
                    id = "${messenger.network}-$kind",
                    rows = rest.filter { it.target.network == messenger.network && it.target.kind == kind },
                    network = messenger.network,
                    kind = kind,
                )
            }
        }
    return listOf(
        PickerSection(PINNED_SECTION, pinned, showNetwork = severalNetworks),
        PickerSection("profiles", profiles, kind = TargetKind.PROFILE, showNetwork = true),
    ) + blocks
}

/** Whether search or filters currently hide recipients. */
internal fun isNarrowed(
    query: String,
    filter: TargetFilter,
): Boolean = query.isNotBlank() || filter != TargetFilter()
