package org.aufner.multiposter.settings

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.aufner.multiposter.domain.AfterSend
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import java.nio.file.Files

@OptIn(ExperimentalCoroutinesApi::class)
class SettingsStoreTest {
    @Test
    fun settingsRoundTripAndFolderNormalization() =
        runTest {
            val file = Files.createTempDirectory("multiposter-settings").resolve("settings.json").toFile()
            val firstScope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))
            val firstStore = SettingsStore(file, firstScope)
            val expected =
                Settings(
                    caption = "Guten Morgen!",
                    selectedKeys = setOf("TELEGRAM:1", "WHATSAPP:2"),
                    afterSend = AfterSend.MOVE,
                    moveFolder = "DCIM/Morgen/",
                    galleryFolderId = 42L,
                    recentGalleryFolderIds = listOf(42L),
                )
            firstStore.updateCaption(expected.caption)
            firstStore.updateSelectedKeys(expected.selectedKeys)
            firstStore.updateAfterSend(expected.afterSend)
            firstStore.updateMoveFolder("DCIM/Morgen")
            firstStore.updateGalleryFolder(42L)
            assertEquals(expected, firstStore.current())
            firstScope.cancel()

            val secondScope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))
            val secondStore = SettingsStore(file, secondScope)
            assertEquals(expected, secondStore.current())
            secondStore.updateGalleryFolder(null)
            assertNull(secondStore.current().galleryFolderId)
            secondScope.cancel()
            file.parentFile?.deleteRecursively()
        }

    @Test
    fun legacySettingsWithoutGalleryFolderIdStillDeserialize() =
        runTest {
            val file = Files.createTempDirectory("multiposter-legacy").resolve("settings.json").toFile()
            file.writeText(
                """{"caption":"Hallo","selectedKeys":["TELEGRAM:1"],"afterSend":"KEEP","moveFolder":"Pictures/Alt/"}""",
            )
            val scope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))

            val loaded = SettingsStore(file, scope).current()

            assertEquals(
                Settings(
                    caption = "Hallo",
                    selectedKeys = setOf("TELEGRAM:1"),
                    afterSend = AfterSend.KEEP,
                    moveFolder = "Pictures/Alt/",
                    galleryFolderId = null,
                ),
                loaded,
            )

            scope.cancel()
            file.parentFile?.deleteRecursively()
        }

    @Test
    fun corruptFileUsesDefaults() =
        runTest {
            val file = Files.createTempDirectory("multiposter-corrupt").resolve("settings.json").toFile()
            file.writeText("{invalid")
            val scope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))

            assertEquals(Settings(), SettingsStore(file, scope).current())

            scope.cancel()
            file.parentFile?.deleteRecursively()
        }

    @Test
    fun recentGalleryFoldersMoveToFrontDedupeCapAtFiveAndSurviveAllPhotos() =
        runTest {
            val file = Files.createTempDirectory("multiposter-recents").resolve("settings.json").toFile()
            val scope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))
            val store = SettingsStore(file, scope)

            listOf(1L, 2L, 3L, 4L, 5L, 6L, 3L).forEach { store.updateGalleryFolder(it) }
            assertEquals(listOf(3L, 6L, 5L, 4L, 2L), store.current().recentGalleryFolderIds)

            store.updateGalleryFolder(null)
            assertNull(store.current().galleryFolderId)
            assertEquals(listOf(3L, 6L, 5L, 4L, 2L), store.current().recentGalleryFolderIds)

            scope.cancel()
            file.parentFile?.deleteRecursively()
        }

    @Test
    fun defaultKeysRoundTripAndLegacyFilesKeepEmptyDefaults() =
        runTest {
            val file = Files.createTempDirectory("multiposter-defaults").resolve("settings.json").toFile()
            val scope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))
            val store = SettingsStore(file, scope)
            store.updateDefaultKeys(setOf("TELEGRAM:chat:1", "WHATSAPP:1@s.whatsapp.net"))
            assertEquals(setOf("TELEGRAM:chat:1", "WHATSAPP:1@s.whatsapp.net"), store.current().defaultKeys)
            scope.cancel()

            val secondScope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))
            val secondStore = SettingsStore(file, secondScope)
            assertEquals(setOf("TELEGRAM:chat:1", "WHATSAPP:1@s.whatsapp.net"), secondStore.current().defaultKeys)
            secondStore.updateDefaultKeys(emptySet())
            assertEquals(emptySet<String>(), secondStore.current().defaultKeys)
            secondScope.cancel()

            file.writeText(
                """{"caption":"Hallo","selectedKeys":["TELEGRAM:1"],"afterSend":"KEEP","moveFolder":"Pictures/Alt/"}""",
            )
            val thirdScope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))
            assertEquals(emptySet<String>(), SettingsStore(file, thirdScope).current().defaultKeys)
            thirdScope.cancel()
            file.parentFile?.deleteRecursively()
        }

    @Test
    fun toggleDefaultKeyStarsAndUnstars() =
        runTest {
            val file = Files.createTempDirectory("multiposter-toggle").resolve("settings.json").toFile()
            val scope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))
            val store = SettingsStore(file, scope)

            store.toggleDefaultKey("TELEGRAM:chat:1")
            assertEquals(setOf("TELEGRAM:chat:1"), store.current().defaultKeys)
            store.toggleDefaultKey("WHATSAPP:1@s.whatsapp.net")
            assertEquals(setOf("TELEGRAM:chat:1", "WHATSAPP:1@s.whatsapp.net"), store.current().defaultKeys)
            store.toggleDefaultKey("TELEGRAM:chat:1")
            assertEquals(setOf("WHATSAPP:1@s.whatsapp.net"), store.current().defaultKeys)

            scope.cancel()
            file.parentFile?.deleteRecursively()
        }

    @Test
    fun moveFolderValidationNormalizesOnlyAllowedRoots() {
        assertEquals("Pictures/Archive/", normalizeMoveFolder("Pictures/Archive"))
        assertEquals("DCIM/", normalizeMoveFolder("DCIM/"))
        assertNull(normalizeMoveFolder("Download/Archive"))
        assertNull(normalizeMoveFolder("Pictures/../private"))
    }

    @Test
    fun legacy021SettingsLoadWithEmptyRecipientLists() =
        runTest {
            val file = Files.createTempDirectory("multiposter-021").resolve("settings.json").toFile()
            file.writeText(
                """{"caption":"Morgen","selectedKeys":["TELEGRAM:1"],"defaultKeys":["TELEGRAM:1"],""" +
                    """"afterSend":"MOVE","moveFolder":"Pictures/Morgen/","galleryFolderId":7,""" +
                    """"recentGalleryFolderIds":[7,3]}""",
            )
            val scope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))

            val loaded = SettingsStore(file, scope).current()

            assertEquals(
                Settings(
                    caption = "Morgen",
                    selectedKeys = setOf("TELEGRAM:1"),
                    defaultKeys = setOf("TELEGRAM:1"),
                    afterSend = AfterSend.MOVE,
                    moveFolder = "Pictures/Morgen/",
                    galleryFolderId = 7L,
                    recentGalleryFolderIds = listOf(7L, 3L),
                ),
                loaded,
            )
            assertTrue(loaded.recipientLists.isEmpty())

            scope.cancel()
            file.parentFile?.deleteRecursively()
        }

    @Test
    fun recipientListsRoundTripAcrossStoreInstances() =
        runTest {
            val file = Files.createTempDirectory("multiposter-lists").resolve("settings.json").toFile()
            val scope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))
            val store = SettingsStore(file, scope)
            store.saveRecipientList("Morgen", setOf("TELEGRAM:1", "WHATSAPP:2@s.whatsapp.net"))
            store.saveRecipientList("Laufgruppe", setOf("TELEGRAM:3"))
            val lists = store.current().recipientLists
            assertEquals(listOf("Morgen", "Laufgruppe"), lists.map { it.name })
            assertTrue(lists.all { it.id.isNotBlank() })
            scope.cancel()

            val secondScope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))
            assertEquals(lists, SettingsStore(file, secondScope).current().recipientLists)
            secondScope.cancel()
            file.parentFile?.deleteRecursively()
        }

    @Test
    fun saveRecipientListTrimsNameAndAcceptsFortyCharacters() =
        runTest {
            val file = Files.createTempDirectory("multiposter-list-trim").resolve("settings.json").toFile()
            val scope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))
            val store = SettingsStore(file, scope)

            store.saveRecipientList("  Morgen  ", setOf("TELEGRAM:1"))
            val list = store.current().recipientLists.single()
            assertEquals("Morgen", list.name)
            assertEquals(setOf("TELEGRAM:1"), list.keys)

            val forty = "x".repeat(MAX_RECIPIENT_LIST_NAME_LENGTH)
            store.saveRecipientList(forty, emptySet())
            assertEquals(
                forty,
                store
                    .current()
                    .recipientLists
                    .last()
                    .name,
            )

            scope.cancel()
            file.parentFile?.deleteRecursively()
        }

    @Test
    fun saveRecipientListRejectsInvalidAndDuplicateNamesWithoutChangingTheStore() =
        runTest {
            val file = Files.createTempDirectory("multiposter-list-invalid").resolve("settings.json").toFile()
            val scope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))
            val store = SettingsStore(file, scope)
            store.saveRecipientList("Morgen", setOf("TELEGRAM:1"))
            val before = store.current()

            listOf("   ", "x".repeat(MAX_RECIPIENT_LIST_NAME_LENGTH + 1), "morgen", "MORGEN").forEach { name ->
                try {
                    store.saveRecipientList(name, setOf("TELEGRAM:2"))
                    fail("Expected IllegalArgumentException for an invalid or duplicate name.")
                } catch (expected: IllegalArgumentException) {
                    // The store must stay unchanged after a refused save.
                }
                assertEquals(before, store.current())
            }

            scope.cancel()
            file.parentFile?.deleteRecursively()
        }

    @Test
    fun renameRecipientListKeepsIdAndMembersAndValidates() =
        runTest {
            val file = Files.createTempDirectory("multiposter-list-rename").resolve("settings.json").toFile()
            val scope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))
            val store = SettingsStore(file, scope)
            store.saveRecipientList("Morgen", setOf("TELEGRAM:1"))
            store.saveRecipientList("Abend", setOf("TELEGRAM:2"))
            val morgen = store.current().recipientLists.first()

            store.renameRecipientList(morgen.id, "  Früh  ")
            val renamed = store.current().recipientLists.first()
            assertEquals(morgen.id, renamed.id)
            assertEquals("Früh", renamed.name)
            assertEquals(morgen.keys, renamed.keys)

            try {
                store.renameRecipientList(morgen.id, "abend")
                fail("Expected IllegalArgumentException for a duplicate name.")
            } catch (expected: IllegalArgumentException) {
                // Renaming onto another list's name is refused, case-insensitively.
            }
            assertEquals(
                "Früh",
                store
                    .current()
                    .recipientLists
                    .first()
                    .name,
            )

            store.renameRecipientList(morgen.id, "FRÜH")
            assertEquals(
                "FRÜH",
                store
                    .current()
                    .recipientLists
                    .first()
                    .name,
            )
            store.renameRecipientList("unknown", "Egal")
            assertEquals(2, store.current().recipientLists.size)

            scope.cancel()
            file.parentFile?.deleteRecursively()
        }

    @Test
    fun replaceMembersAndDeleteLeaveOtherListsUntouched() =
        runTest {
            val file = Files.createTempDirectory("multiposter-list-replace").resolve("settings.json").toFile()
            val scope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))
            val store = SettingsStore(file, scope)
            store.saveRecipientList("Morgen", setOf("TELEGRAM:1"))
            store.saveRecipientList("Abend", setOf("TELEGRAM:2"))
            val (morgen, abend) = store.current().recipientLists

            store.replaceRecipientListMembers(morgen.id, setOf("WHATSAPP:9"))
            assertEquals(
                setOf("WHATSAPP:9"),
                store
                    .current()
                    .recipientLists
                    .first()
                    .keys,
            )
            assertEquals(
                "Morgen",
                store
                    .current()
                    .recipientLists
                    .first()
                    .name,
            )
            store.replaceRecipientListMembers("unknown", setOf("TELEGRAM:1"))
            assertEquals(
                setOf("WHATSAPP:9"),
                store
                    .current()
                    .recipientLists
                    .first()
                    .keys,
            )

            store.deleteRecipientList(morgen.id)
            assertEquals(listOf(abend), store.current().recipientLists)
            store.deleteRecipientList("unknown")
            assertEquals(listOf(abend), store.current().recipientLists)

            scope.cancel()
            file.parentFile?.deleteRecursively()
        }
}
