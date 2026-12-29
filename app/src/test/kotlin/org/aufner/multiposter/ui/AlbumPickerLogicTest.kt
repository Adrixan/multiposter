package org.aufner.multiposter.ui

import android.net.TestUri
import org.aufner.multiposter.domain.PhotoFolder
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class AlbumPickerLogicTest {
    private val folders =
        listOf(
            folder(1L, "München Urlaub", "Pictures/München", 2_000L),
            folder(2L, "Café Graz", "Pictures/Café", 5_000L),
            folder(3L, "Camera", "DCIM/Camera", 9_000L),
            folder(4L, "Camera", "Pictures/Camera", 3_000L),
            folder(5L, "Äpfel & Birnen", "Pictures/Obst", 1_000L),
            folder(6L, "Straße", "DCIM/Straße", 4_000L),
            folder(7L, "", "Download", 500L),
        )

    @Test
    fun filterFoldersMatchesNameAndPathCaseAndAccentInsensitively() {
        assertEquals(folders, filterFolders(folders, "   ", "Unbenannter Ordner"))
        assertEquals(listOf(1L), filterFolders(folders, "munchen").map { it.id })
        assertEquals(listOf(1L), filterFolders(folders, "MÜNCHEN").map { it.id })
        assertEquals(listOf(2L), filterFolders(folders, "cafe").map { it.id })
        assertEquals(listOf(5L), filterFolders(folders, "apfel").map { it.id })
        assertEquals(listOf(6L), filterFolders(folders, "strasse").map { it.id })
        assertEquals(listOf(3L, 4L), filterFolders(folders, "CAMERA").map { it.id })
        assertEquals(listOf(3L), filterFolders(folders, "dcim/cam").map { it.id })
        assertEquals(listOf(7L), filterFolders(folders, "unbenannt", "Unbenannter Ordner").map { it.id })
        assertTrue(filterFolders(folders, "nicht-vorhanden").isEmpty())
    }

    @Test
    fun sortFoldersSupportsNewestFirstAndGermanAlphabetical() {
        assertEquals(
            listOf(3L, 2L, 6L, 4L, 1L, 5L, 7L),
            sortFolders(folders, FolderSortOrder.NEWEST_FIRST, "Unbenannter Ordner").map { it.id },
        )

        val alpha = sortFolders(folders.take(6), FolderSortOrder.ALPHABETICAL, "Unbenannter Ordner")
        assertEquals(
            listOf(5L, 2L, 3L, 4L, 1L, 6L),
            alpha.map { it.id },
        )
    }

    @Test
    fun resolveRecentFoldersCapsAtFiveDedupesAndSkipsMissing() {
        val recent = resolveRecentFolders(listOf(99L, 3L, 2L, 3L, 100L, 4L, 1L, 5L, 6L), folders)
        assertEquals(listOf(3L, 2L, 4L, 1L, 5L), recent.map { it.id })
    }

    private fun folder(
        id: Long,
        name: String,
        relativePath: String,
        newestDateMillis: Long,
    ): PhotoFolder =
        PhotoFolder(
            id = id,
            name = name,
            photoCount = 3,
            coverUri = TestUri("content://media/images/$id"),
            relativePath = relativePath,
            newestDateMillis = newestDateMillis,
        )
}
