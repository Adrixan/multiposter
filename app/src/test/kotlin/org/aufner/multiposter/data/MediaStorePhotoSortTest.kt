package org.aufner.multiposter.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class MediaStorePhotoSortTest {
    @Test
    fun sortsByResolvedDateThenIdAcrossAllRowsBeforeApplyingLimit() {
        val rows =
            sequenceOf(
                ImageRow(
                    mediaId = 1L,
                    displayName = "old-camera.jpg",
                    dateTakenMillis = 1_000_000_000_000L,
                    dateAddedSeconds = 1_800_000_000L,
                    dateModifiedSeconds = 10L,
                ),
                ImageRow(
                    mediaId = 2L,
                    displayName = "whatsapp-null-taken.jpg",
                    dateTakenMillis = null,
                    dateAddedSeconds = 1_700_000_000L,
                    dateModifiedSeconds = 20L,
                ),
                ImageRow(
                    mediaId = 3L,
                    displayName = "screenshot-zero-taken.png",
                    dateTakenMillis = 0L,
                    dateAddedSeconds = 1_750_000_000L,
                    dateModifiedSeconds = 30L,
                ),
                ImageRow(
                    mediaId = 4L,
                    displayName = "newest-camera.jpg",
                    dateTakenMillis = 1_760_000_000_000L,
                    dateAddedSeconds = 1_760_000_000L,
                    dateModifiedSeconds = 40L,
                ),
            )

        val result = selectRecentImageRows(rows, limit = 3)

        assertEquals(listOf(4L, 3L, 2L), result.map { it.mediaId })
        assertEquals(
            listOf(1_760_000_000_000L, 1_750_000_000_000L, 1_700_000_000_000L),
            result.map { it.dateMillis },
        )
        assertEquals(listOf(40L, 30L, 20L), result.map { it.dateModifiedSeconds })
    }

    @Test
    fun breaksTimestampTiesByMediaIdDescending() {
        val rows =
            sequenceOf(
                ImageRow(mediaId = 10L, displayName = "a.jpg", dateTakenMillis = 5_000L, dateAddedSeconds = 5L),
                ImageRow(mediaId = 30L, displayName = "c.jpg", dateTakenMillis = null, dateAddedSeconds = 5L),
                ImageRow(mediaId = 20L, displayName = "b.jpg", dateTakenMillis = 5_000L, dateAddedSeconds = 1L),
                ImageRow(mediaId = 40L, displayName = "d.jpg", dateTakenMillis = null, dateAddedSeconds = null),
                ImageRow(mediaId = 50L, displayName = "e.jpg", dateTakenMillis = 0L, dateAddedSeconds = -1L),
            )

        val result = selectRecentImageRows(rows, limit = 10)

        assertEquals(listOf(30L, 20L, 10L, 50L, 40L), result.map { it.mediaId })
    }

    @Test
    fun filtersBySinceMillisUsingResolvedDateAndHandlesNonPositiveLimit() {
        val rows =
            sequenceOf(
                ImageRow(mediaId = 1L, displayName = "before.jpg", dateTakenMillis = 999L, dateAddedSeconds = 100L),
                ImageRow(mediaId = 2L, displayName = "exact.jpg", dateTakenMillis = null, dateAddedSeconds = 1L),
                ImageRow(mediaId = 3L, displayName = "after.jpg", dateTakenMillis = 1_500L, dateAddedSeconds = 1L),
                ImageRow(mediaId = 4L, displayName = "unknown.jpg", dateTakenMillis = null, dateAddedSeconds = null),
            )

        val filtered = selectRecentImageRows(rows, limit = 10, sinceMillis = 1_000L)
        assertEquals(listOf(3L, 2L), filtered.map { it.mediaId })

        assertTrue(selectRecentImageRows(rows, limit = 0).isEmpty())
        assertTrue(selectRecentImageRows(rows, limit = -5).isEmpty())
    }
}
