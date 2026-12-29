package org.aufner.multiposter.ui

import org.aufner.multiposter.domain.ChatTarget
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.TargetKind
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class TargetFilterTest {
    @Test
    fun emptyFilterMatchesEverything() {
        assertTrue(matchesTargetFilters(row(), "", TargetFilter()))
        assertTrue(matchesTargetFilters(row(), "   ", TargetFilter()))
    }

    @Test
    fun networkChipsCombineAsOr() {
        val both = TargetFilter(networks = setOf(Network.TELEGRAM, Network.WHATSAPP))
        assertTrue(matchesTargetFilters(row(network = Network.TELEGRAM), "", both))
        assertTrue(matchesTargetFilters(row(network = Network.WHATSAPP), "", both))
        val telegramOnly = TargetFilter(networks = setOf(Network.TELEGRAM))
        assertTrue(matchesTargetFilters(row(network = Network.TELEGRAM), "", telegramOnly))
        assertFalse(matchesTargetFilters(row(network = Network.WHATSAPP), "", telegramOnly))
    }

    @Test
    fun kindChipsCombineAsOr() {
        val both = TargetFilter(kinds = setOf(TargetKind.GROUP, TargetKind.CHAT))
        assertTrue(matchesTargetFilters(row(kind = TargetKind.GROUP), "", both))
        assertTrue(matchesTargetFilters(row(kind = TargetKind.CHAT), "", both))
        val chatsOnly = TargetFilter(kinds = setOf(TargetKind.CHAT))
        assertFalse(matchesTargetFilters(row(kind = TargetKind.GROUP), "", chatsOnly))
    }

    @Test
    fun networkAndKindCombineAsAnd() {
        val filter = TargetFilter(networks = setOf(Network.TELEGRAM), kinds = setOf(TargetKind.CHAT))
        assertTrue(matchesTargetFilters(row(network = Network.TELEGRAM, kind = TargetKind.CHAT), "", filter))
        assertFalse(matchesTargetFilters(row(network = Network.TELEGRAM, kind = TargetKind.GROUP), "", filter))
        assertFalse(matchesTargetFilters(row(network = Network.WHATSAPP, kind = TargetKind.CHAT), "", filter))
    }

    @Test
    fun searchCombinesWithFilters() {
        val filter = TargetFilter(networks = setOf(Network.TELEGRAM))
        assertTrue(matchesTargetFilters(row(title = "Ärzte"), "arzte", filter))
        assertFalse(matchesTargetFilters(row(title = "Ärzte", network = Network.WHATSAPP), "arzte", filter))
        assertFalse(matchesTargetFilters(row(title = "Laufgruppe"), "arzte", filter))
    }

    @Test
    fun selectedAndDefaultTogglesNarrowFurther() {
        assertTrue(matchesTargetFilters(row(selected = true), "", TargetFilter(selectedOnly = true)))
        assertFalse(matchesTargetFilters(row(selected = false), "", TargetFilter(selectedOnly = true)))
        assertTrue(matchesTargetFilters(row(isDefault = true), "", TargetFilter(defaultsOnly = true)))
        assertFalse(matchesTargetFilters(row(isDefault = false), "", TargetFilter(defaultsOnly = true)))
        val both = TargetFilter(selectedOnly = true, defaultsOnly = true)
        assertTrue(matchesTargetFilters(row(selected = true, isDefault = true), "", both))
        assertFalse(matchesTargetFilters(row(selected = true, isDefault = false), "", both))
    }

    private fun row(
        network: Network = Network.TELEGRAM,
        kind: TargetKind = TargetKind.GROUP,
        selected: Boolean = false,
        isDefault: Boolean = false,
        title: String = "Gruppe",
    ) = TargetUiState(ChatTarget(network, "id", title, kind), selected, isDefault)
}
