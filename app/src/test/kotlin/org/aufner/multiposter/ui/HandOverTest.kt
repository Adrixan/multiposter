package org.aufner.multiposter.ui

import org.aufner.multiposter.domain.ChatTarget
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.photoNetworks
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File

class HandOverTest {
    @get:Rule val folder = TemporaryFolder()

    private fun row(network: Network) =
        TargetUiState(ChatTarget(network, "1", "Sunrise"), selected = true, status = TargetStatus.FAILED)

    @Test
    fun onlyASurelyMissingPhotoPostGoesToTheServicesApp() {
        photoNetworks.forEach { assertTrue(row(it).canHandOver) }
        assertFalse(row(Network.X).copy(uncertain = true).canHandOver)
        assertFalse(row(Network.X).copy(status = TargetStatus.SENT).canHandOver)
        assertFalse(row(Network.SIGNAL).canHandOver)
    }

    @Test
    fun theOtherAppGetsItsOwnCopyAndOldCopiesDisappear() {
        val photo = folder.newFile("photo.jpg").apply { writeBytes(byteArrayOf(1, 2, 3)) }
        val first = checkNotNull(sharedCopy(folder.root, photo))
        assertEquals("shared", first.parentFile?.name)
        assertArrayEquals(photo.readBytes(), first.readBytes())

        val second = checkNotNull(sharedCopy(folder.root, photo))
        assertTrue(first.isFile)
        checkNotNull(sharedCopy(folder.root, photo, now = System.currentTimeMillis() + 2 * 60 * 60 * 1000))
        assertFalse(first.exists() || second.exists())
        assertTrue(photo.isFile)
        assertNull(sharedCopy(folder.root, File(folder.root, "gone.jpg")))
    }
}
