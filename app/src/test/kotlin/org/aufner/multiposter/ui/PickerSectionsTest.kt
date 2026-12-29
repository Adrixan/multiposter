package org.aufner.multiposter.ui

import org.aufner.multiposter.domain.ChatTarget
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.TargetKind
import org.aufner.multiposter.settings.RecipientList
import org.aufner.multiposter.settings.Settings
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class PickerSectionsTest {
    private fun rows(
        network: Network,
        count: Int,
        kind: TargetKind = TargetKind.GROUP,
    ) = List(count) { TargetUiState(ChatTarget(network, "$kind$it", "Ziel $it", kind)) }

    private fun state(targets: List<TargetUiState>) =
        ComposeUiState(
            isLoading = false,
            targets = targets,
            messengers =
                targets.map { it.target.network }.distinct().map {
                    MessengerUiState(it, isLinked = true, isLoading = false)
                },
        )

    @Test
    fun fewRecipientsStayOnePlainList() {
        val state = state(rows(Network.TELEGRAM, 3) + rows(Network.WHATSAPP, 5)).toggled(0)
        assertFalse(state.hasManyTargets())
        val section = pickerSections(state).single()
        assertEquals(PLAIN_SECTION, section.id)
        assertEquals(state.targets, section.rows)
        assertTrue(section.showNetwork)
    }

    @Test
    fun manyRecipientsShowTheSelectionFirstAndEveryRowOnce() {
        val state =
            state(
                rows(Network.TELEGRAM, 30) + rows(Network.WHATSAPP, 30) + rows(Network.BLUESKY, 1, TargetKind.PROFILE),
            ).toggled(35)
                .repinned()
        val sections = pickerSections(state)
        assertEquals(PINNED_SECTION, sections.first().id)
        assertEquals(listOf(state.targets[35]), sections.first().rows)
        assertEquals(state.targets.size, sections.flatMap { it.rows }.distinct().size)
        assertEquals(state.targets.size, sections.sumOf { it.rows.size })
    }

    @Test
    fun aSingleTickDoesNotMoveTheRow() {
        val state = state(rows(Network.TELEGRAM, 30))
        val before = pickerSections(state).map { section -> section.rows.map { it.target.key } }
        assertEquals(before, pickerSections(state.toggled(12)).map { section -> section.rows.map { it.target.key } })
    }

    @Test
    fun searchLooksThroughTheSelectionToo() {
        val state = state(rows(Network.TELEGRAM, 30)).toggled(12).repinned()
        val found = pickerSections(state, query = "Ziel 12").single()
        assertEquals(listOf(state.targets[12]), found.rows)
    }

    @Test
    fun aStartedRunShowsOnlyItsRecipientsWithFailuresFirst() {
        val rows = rows(Network.TELEGRAM, 30).toMutableList()
        rows[3] = rows[3].copy(selected = true, status = TargetStatus.SENT)
        rows[4] = rows[4].copy(selected = true, status = TargetStatus.FAILED, retryable = true)
        val section = pickerSections(state(rows)).single()
        assertEquals(listOf(rows[4], rows[3]), section.rows)
    }

    @Test
    fun theButtonNamesTheFirstThingInTheWay() {
        val empty = state(rows(Network.TELEGRAM, 2)).copy(caption = "")
        assertEquals(SendBlock.NO_TARGET, sendBlock(empty))
        assertEquals(SendBlock.NO_CAPTION, sendBlock(empty.toggled(0)))
        assertEquals(null, sendBlock(empty.toggled(0).copy(caption = "Morgen!")))
    }

    @Test
    fun onlyANewSelectionOfSeveralCanBecomeAList() {
        val one = state(rows(Network.TELEGRAM, 3)).toggled(0)
        assertFalse(canSaveAsList(one))
        val two = one.toggled(1)
        assertTrue(canSaveAsList(two))
        val saved = Settings(recipientLists = listOf(RecipientList("1", "Morgen", two.selectedKeys)))
        assertFalse(canSaveAsList(two.copy(settings = saved)))
    }

    @Test
    fun aListTicksRecipientsThatAreStillLoading() {
        val list = RecipientList("1", "Morgen", setOf("TELEGRAM:GROUP0", "WHATSAPP:x"))
        val loading =
            state(rows(Network.TELEGRAM, 2)).let {
                it.copy(
                    settings = Settings(recipientLists = listOf(list)),
                    messengers = it.messengers + MessengerUiState(Network.WHATSAPP),
                )
            }
        val picked = loading.withListToggled(list)
        assertEquals(setOf("WHATSAPP:x"), picked.pendingKeys)
        assertEquals(setOf("TELEGRAM:GROUP0"), picked.selectedKeys)
        val loaded = picked.withLoadedTargets(Network.WHATSAPP, listOf(ChatTarget(Network.WHATSAPP, "x", "X")))
        assertEquals(list.keys, loaded.selectedKeys)
        assertTrue(loaded.pendingKeys.isEmpty())
    }

    private fun ComposeUiState.toggled(index: Int) = withTarget(targets[index].target.key) { it.copy(selected = true) }
}
