package org.aufner.multiposter.ui

import org.aufner.multiposter.settings.RecipientList
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class RecipientListLogicTest {
    private val listA = RecipientList("a", "A", setOf("TELEGRAM:1", "TELEGRAM:2"))
    private val listB = RecipientList("b", "B", setOf("TELEGRAM:2", "TELEGRAM:3"))
    private val loaded = setOf("TELEGRAM:1", "TELEGRAM:2", "TELEGRAM:3")

    @Test
    fun tapTicksAllAvailableMembers() {
        val toggled = toggledListSelection(listA, listOf(listA, listB), loaded, emptySet())
        assertEquals(setOf("TELEGRAM:1", "TELEGRAM:2"), toggled)
    }

    @Test
    fun secondTapUnticksWhenActive() {
        val selected = setOf("TELEGRAM:1", "TELEGRAM:2")
        assertTrue(isRecipientListActive(listA, loaded, selected))
        assertEquals(emptySet<String>(), toggledListSelection(listA, listOf(listA, listB), loaded, selected))
    }

    @Test
    fun partiallyTickedListIsNotActiveAndTicksTheRest() {
        val selected = setOf("TELEGRAM:1")
        assertFalse(isRecipientListActive(listA, loaded, selected))
        val toggled = toggledListSelection(listA, listOf(listA, listB), loaded, selected)
        assertEquals(setOf("TELEGRAM:1", "TELEGRAM:2"), toggled)
    }

    @Test
    fun sharedMembersOfAnotherActiveListStayTicked() {
        val selected = loaded
        assertTrue(isRecipientListActive(listA, loaded, selected))
        assertTrue(isRecipientListActive(listB, loaded, selected))
        val toggled = toggledListSelection(listA, listOf(listA, listB), loaded, selected)
        assertEquals(setOf("TELEGRAM:2", "TELEGRAM:3"), toggled)
    }

    @Test
    fun unavailableMembersAreIgnoredAndNeverDropped() {
        val withMissing = RecipientList("c", "C", setOf("TELEGRAM:1", "TELEGRAM:gone"))
        val partial = setOf("TELEGRAM:1")
        val toggled = toggledListSelection(withMissing, listOf(withMissing), partial, emptySet())
        assertEquals(setOf("TELEGRAM:1"), toggled)
        assertEquals(setOf("TELEGRAM:1", "TELEGRAM:gone"), withMissing.keys)
    }

    @Test
    fun listWithoutAvailableTargetsIsInactiveAndCannotToggle() {
        val empty = RecipientList("d", "D", setOf("TELEGRAM:gone"))
        assertFalse(isRecipientListActive(empty, loaded, emptySet()))
        assertEquals(emptySet<String>(), toggledListSelection(empty, listOf(empty), loaded, emptySet()))
    }

    @Test
    fun availableKeysAreTheIntersectionWithLoadedTargets() {
        assertEquals(setOf("TELEGRAM:1", "TELEGRAM:2"), availableListKeys(listA, loaded))
        assertEquals(emptySet<String>(), availableListKeys(listA, emptySet()))
    }
}
