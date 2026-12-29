package org.aufner.multiposter.ui

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class TargetSearchTest {
    @Test
    fun blankQueryMatchesEverything() {
        assertTrue(matchesTargetQuery("Ärzte Gruppe", ""))
        assertTrue(matchesTargetQuery("Ärzte Gruppe", "   "))
    }

    @Test
    fun matchesCaseInsensitivelyAsSubstring() {
        assertTrue(matchesTargetQuery("Laufgruppe Graz", "GRAZ"))
        assertTrue(matchesTargetQuery("Laufgruppe Graz", "ruppe"))
        assertFalse(matchesTargetQuery("Laufgruppe Graz", "Wien"))
    }

    @Test
    fun umlautsMatchTheirBaseLettersInBothDirections() {
        assertTrue(matchesTargetQuery("Ärzte", "arzte"))
        assertTrue(matchesTargetQuery("Ärzte", "ÄRZ"))
        assertTrue(matchesTargetQuery("Grüße", "grusse"))
        assertTrue(matchesTargetQuery("Grüsse", "grüße"))
        assertTrue(matchesTargetQuery("Büro Öffen", "buro off"))
        assertFalse(matchesTargetQuery("Büro", "buero"))
        assertFalse(matchesTargetQuery("Ärzte", "auto"))
    }

    @Test
    fun queryIsTrimmed() {
        assertTrue(matchesTargetQuery("Familie", "  fam  "))
    }
}
