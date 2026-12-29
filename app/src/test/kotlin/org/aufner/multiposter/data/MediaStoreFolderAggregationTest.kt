package org.aufner.multiposter.data

import android.net.TestUri
import org.junit.Assert.assertEquals
import org.junit.Assert.assertSame
import org.junit.Test

class MediaStoreFolderAggregationTest {
    @Test
    fun aggregatesFoldersNewestFirstWithCoverUriAndCounts() {
        val newestCamera = TestUri("content://media/images/10")
        val newestDownloads = TestUri("content://media/images/9")
        val olderCamera = TestUri("content://media/images/8")
        val blankBucket = TestUri("content://media/images/7")

        val result =
            aggregateFolders(
                sequenceOf(
                    BucketRow(1L, " Camera ", newestCamera),
                    BucketRow(2L, "Downloads", newestDownloads),
                    BucketRow(1L, "Camera", olderCamera),
                    BucketRow(3L, "   ", blankBucket),
                ),
            )

        // android.net.Uri.equals is a stub in local unit tests, so compare covers by identity.
        assertEquals(
            listOf(Triple(1L, "Camera", 2), Triple(2L, "Downloads", 1), Triple(3L, "", 1)),
            result.map { Triple(it.id, it.name, it.photoCount) },
        )
        assertSame(newestCamera, result[0].coverUri)
        assertSame(newestDownloads, result[1].coverUri)
        assertSame(blankBucket, result[2].coverUri)
    }

    @Test
    fun aggregatesNewestDateRelativePathAndSortsByNewestDate() {
        val olderCamera = TestUri("content://media/images/1")
        val newerCamera = TestUri("content://media/images/2")
        val whatsappPhoto = TestUri("content://media/images/3")
        val otherCamera = TestUri("content://media/images/4")

        val result =
            aggregateFolders(
                sequenceOf(
                    BucketRow(1L, "Camera", olderCamera, "DCIM/Camera/", 1_000L),
                    BucketRow(2L, "WhatsApp Images", whatsappPhoto, "Pictures/WhatsApp Images/", 5_000L),
                    BucketRow(1L, "Camera", newerCamera, "DCIM/Camera/", 9_000L),
                    BucketRow(3L, "Camera", otherCamera, "Pictures/Camera/", 3_000L),
                ),
            )

        assertEquals(listOf(1L, 2L, 3L), result.map { it.id })
        assertEquals(
            listOf("DCIM/Camera", "Pictures/WhatsApp Images", "Pictures/Camera"),
            result.map { it.relativePath },
        )
        assertEquals(listOf(9_000L, 5_000L, 3_000L), result.map { it.newestDateMillis })
        assertEquals(listOf(2, 1, 1), result.map { it.photoCount })
        assertSame(newerCamera, result[0].coverUri)
        assertSame(whatsappPhoto, result[1].coverUri)
        assertSame(otherCamera, result[2].coverUri)
    }

    @Test
    fun resolveRowDateMillisPrefersDateTakenAndFallsBackToDateAddedMillis() {
        assertEquals(1_700_000_000_500L, resolveRowDateMillis(1_700_000_000_500L, 1_600_000_000L))
        assertEquals(1_700_000_000_000L, resolveRowDateMillis(null, 1_700_000_000L))
        assertEquals(1_700_000_000_000L, resolveRowDateMillis(0L, 1_700_000_000L))
        assertEquals(0L, resolveRowDateMillis(null, null))
        assertEquals(0L, resolveRowDateMillis(-1L, 0L))
    }
}
