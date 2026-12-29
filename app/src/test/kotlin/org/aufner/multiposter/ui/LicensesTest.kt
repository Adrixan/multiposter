package org.aufner.multiposter.ui

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class LicensesTest {
    @Test
    fun `sections keep their title and paragraphs`() {
        val sections = licenseSections("a 1.0 (MIT)\nFirst\nline\n\n\nSecond\u000Cb\nText\n")
        assertEquals(listOf("a 1.0 (MIT)", "b"), sections.map { it.title })
        assertEquals(listOf("First\nline", "Second"), sections[0].paragraphs)
    }

    @Test
    fun `the bundled list names every kind of source and has a text for each`() {
        val sections = licenseSections(File("src/main/assets/licenses.txt").readText())
        listOf("whatsmeow", "mautrix-signal", "Android", "libsignal:", "Threads").forEach { name ->
            assertTrue(name, sections.any { name in it.title && it.paragraphs.isNotEmpty() })
        }
        assertTrue(sections.all { it.paragraphs.isNotEmpty() })
    }
}
