package org.aufner.multiposter.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class MediaMathTest {
    @Test
    fun targetSizePreservesLandscapeAspectRatio() {
        assertEquals(1000 to 500, targetSize(2000, 1000, 1000))
    }

    @Test
    fun targetSizePreservesPortraitAspectRatio() {
        assertEquals(500 to 1000, targetSize(1000, 2000, 1000))
    }

    @Test
    fun targetSizePreservesSquareAspectRatio() {
        assertEquals(700 to 700, targetSize(1400, 1400, 700))
    }

    @Test
    fun targetSizeDoesNotUpscale() {
        assertEquals(120 to 80, targetSize(120, 80, 320))
    }

    @Test
    fun targetSizeRoundsOddDimensions() {
        assertEquals(1000 to 750, targetSize(4001, 3001, 1000))
    }

    @Test
    fun targetSizeRejectsNonPositiveDimensionsAndLimit() {
        listOf(
            Triple(0, 1, 320),
            Triple(-1, 1, 320),
            Triple(1, 0, 320),
            Triple(1, -1, 320),
            Triple(1, 1, 0),
            Triple(1, 1, -1),
        ).forEach { (width, height, maxEdge) ->
            assertIllegalArgument { targetSize(width, height, maxEdge) }
        }
    }

    @Test
    fun normaliseRelativePathAddsOneTrailingSlash() {
        assertEquals("Pictures/Family/", normaliseRelativePath("Pictures/Family"))
        assertEquals("DCIM/Camera/", normaliseRelativePath("DCIM/Camera/"))
        assertEquals("Pictures/Family/", normaliseRelativePath("Pictures/Family///"))
    }

    @Test
    fun normaliseRelativePathRejectsInvalidPaths() {
        listOf(
            "Pictures/../private/",
            "Pictures/a/..",
            "/Pictures/Family/",
            "Documents/Family/",
            "Pictures/Family\n",
            "Pictures/${"a".repeat(195)}",
        ).forEach { path ->
            assertNull(normaliseRelativePath(path))
        }
    }

    @Test
    fun normaliseRelativePathEnforcesLengthAfterAddingSlash() {
        assertEquals(
            "Pictures/${"a".repeat(190)}/",
            normaliseRelativePath("Pictures/${"a".repeat(190)}"),
        )
        assertNull(normaliseRelativePath("Pictures/${"a".repeat(191)}"))
    }

    @Test
    fun isStaleUsesStrictTwentyFourHourBoundary() {
        val now = 100_000_000L
        val dayMillis = 24 * 60 * 60 * 1000L

        assertFalse(isStale(now - dayMillis, now))
        assertTrue(isStale(now - dayMillis - 1, now))
        assertFalse(isStale(now, now))
        assertFalse(isStale(now + 1, now))
    }

    private fun assertIllegalArgument(block: () -> Unit) {
        try {
            block()
            throw AssertionError("Expected IllegalArgumentException")
        } catch (_: IllegalArgumentException) {
            // Expected.
        }
    }
}
