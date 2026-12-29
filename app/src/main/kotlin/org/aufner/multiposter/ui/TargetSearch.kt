package org.aufner.multiposter.ui

import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.TargetKind
import java.io.Serializable
import java.util.Locale

/**
 * Case-insensitive title filter for the target picker, umlaut-safe: ä, ö, ü and ß also match their base
 * letters (a, o, u, ss) in both directions, so "arzte" finds "Ärzte" and "Grüße" is found by "grusse".
 * A blank query matches everything.
 */
fun matchesTargetQuery(
    title: String,
    query: String,
): Boolean {
    val needle = foldForSearch(query.trim())
    if (needle.isEmpty()) return true
    return foldForSearch(title).contains(needle)
}

private fun foldForSearch(value: String): String =
    value
        .lowercase(Locale.GERMAN)
        .replace("ä", "a")
        .replace("ö", "o")
        .replace("ü", "u")
        .replace("ß", "ss")

/**
 * Picker filter state, local to the compose screen. Empty sets mean "all": networks combine as OR, kinds
 * as OR, and the pairs, the search text and the two toggles combine as AND. Serializable so
 * rememberSaveable keeps it across recreation.
 */
data class TargetFilter(
    val networks: Set<Network> = emptySet(),
    val kinds: Set<TargetKind> = emptySet(),
    val selectedOnly: Boolean = false,
    val defaultsOnly: Boolean = false,
) : Serializable {
    private companion object {
        private const val serialVersionUID: Long = 1L
    }
}

/** Visibility of one picker row under the search text and all filter chips; never changes selection. */
fun matchesTargetFilters(
    row: TargetUiState,
    query: String,
    filter: TargetFilter,
): Boolean =
    matchesTargetQuery(row.target.title, query) &&
        (filter.networks.isEmpty() || row.target.network in filter.networks) &&
        (filter.kinds.isEmpty() || row.target.kind in filter.kinds) &&
        (!filter.selectedOnly || row.selected) &&
        (!filter.defaultsOnly || row.isDefault)
