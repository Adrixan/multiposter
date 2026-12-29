package org.aufner.multiposter.ui

import android.net.TestUri
import android.net.Uri
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import org.aufner.multiposter.TestDispatcherRule
import org.aufner.multiposter.domain.AfterSend
import org.aufner.multiposter.domain.ChatTarget
import org.aufner.multiposter.domain.Messenger
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.Photo
import org.aufner.multiposter.domain.SendOutcome
import org.aufner.multiposter.fakes.FakeMessenger
import org.aufner.multiposter.fakes.FakePhotoRepository
import org.aufner.multiposter.messenger.SocialError
import org.aufner.multiposter.messenger.SocialException
import org.aufner.multiposter.settings.Settings
import org.aufner.multiposter.settings.SettingsStore
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import java.io.File
import java.nio.file.Files

@OptIn(ExperimentalCoroutinesApi::class)
class ComposeViewModelTest {
    @get:Rule
    val mainDispatcher = TestDispatcherRule()

    @Test
    fun groupsAreMergedSortedAndPreselectedAcrossNetworks() =
        runTest(mainDispatcher.dispatcher) {
            val first = target(Network.TELEGRAM, "z", "Zebra")
            val second = target(Network.WHATSAPP, "a", "Alpha")
            val third = target(Network.TELEGRAM, "m", "Middle")
            val store = settingsStore()
            store.updateSelectedKeys(setOf(second.key, third.key))
            val vm =
                createViewModel(
                    photo = photo(),
                    messengers =
                        listOf(
                            FakeMessenger(Network.TELEGRAM, groups = listOf(first, third)),
                            FakeMessenger(Network.WHATSAPP, groups = listOf(second)),
                        ),
                    store = store,
                )

            advanceUntilIdle()

            assertEquals(
                listOf("Alpha", "Middle", "Zebra"),
                vm.state.value.targets
                    .map { it.target.title },
            )
            assertEquals(
                listOf(true, true, false),
                vm.state.value.targets
                    .map { it.selected },
            )
        }

    @Test
    fun unlinkedMessengerShowsUnlinkedStateAndNoGroups() =
        runTest(mainDispatcher.dispatcher) {
            val group = target(Network.WHATSAPP, "a", "Group")
            val messenger = FakeMessenger(Network.WHATSAPP, linked = false, groups = listOf(group))
            val vm = createViewModel(photo(), listOf(messenger))

            advanceUntilIdle()

            assertEquals(
                false,
                vm.state.value.messengers
                    .single()
                    .isLinked,
            )
            assertTrue(
                vm.state.value.targets
                    .isEmpty(),
            )
        }

    @Test
    fun failedTargetRetriesAloneAndRetainsPreparedFileUntilAllAreSent() =
        runTest(mainDispatcher.dispatcher) {
            val order = mutableListOf<String>()
            val first = target(Network.TELEGRAM, "first", "Alpha")
            val second = target(Network.WHATSAPP, "second", "Beta")
            val telegram = FakeMessenger(Network.TELEGRAM, groups = listOf(first), sendOrder = order)
            val whatsapp = FakeMessenger(Network.WHATSAPP, groups = listOf(second), sendOrder = order)
            telegram.outcomes["first"] =
                ArrayDeque(listOf(SendOutcome.Failed("Verbindung fehlgeschlagen"), SendOutcome.Sent))
            val store = settingsStore()
            store.updateCaption("Morgen!")
            store.updateSelectedKeys(setOf(first.key, second.key))
            val repository = FakePhotoRepository()
            val vm = createViewModel(photo(), listOf(telegram, whatsapp), store, repository)
            advanceUntilIdle()

            vm.send()
            advanceUntilIdle()

            assertEquals(listOf("first", "second"), order)
            assertEquals(
                TargetStatus.FAILED,
                vm.state.value.targets
                    .first { it.target.key == first.key }
                    .status,
            )
            assertEquals(
                TargetStatus.SENT,
                vm.state.value.targets
                    .first { it.target.key == second.key }
                    .status,
            )
            assertTrue(
                vm.state.value.targets
                    .first { it.target.key == first.key }
                    .retryable,
            )
            assertFalse(vm.state.value.showAfterSend)
            assertEquals("Morgen!", store.current().caption)
            assertEquals(setOf(first.key, second.key), store.current().selectedKeys)
            val prepared = repository.preparedFiles.single()
            assertTrue(prepared.exists())

            vm.retry(setOf(first.key))
            advanceUntilIdle()

            assertEquals(listOf("first", "second", "first"), order)
            assertEquals(
                TargetStatus.SENT,
                vm.state.value.targets
                    .first { it.target.key == first.key }
                    .status,
            )
            assertTrue(vm.state.value.showAfterSend)
            assertTrue((telegram.sentFiles + whatsapp.sentFiles).all { it == prepared })
            assertFalse(prepared.exists())
        }

    @Test
    fun aFailedRunKeepsItsCaptionAndTargetsUntilTheRetrySucceeds() =
        runTest(mainDispatcher.dispatcher) {
            val first = target(Network.TELEGRAM, "first", "Alpha")
            val second = target(Network.TELEGRAM, "second", "Beta")
            val telegram = FakeMessenger(Network.TELEGRAM, groups = listOf(first, second))
            telegram.outcomes["first"] = ArrayDeque(listOf(SendOutcome.Failed("x"), SendOutcome.Sent))
            val vm = createViewModel(photo(), listOf(telegram))
            advanceUntilIdle()
            vm.setCaption("Morgen!")
            vm.setSelected(setOf(first.key), true)
            vm.send()
            advanceUntilIdle()

            vm.setSelected(setOf(first.key), false)
            vm.setSelected(setOf(second.key), true)
            vm.setCaption("Neu")
            vm.retryGroups(Network.TELEGRAM)
            vm.retry(setOf(second.key))
            advanceUntilIdle()
            assertFalse(canStartSending(vm.state.value))
            assertEquals("Morgen!", vm.state.value.caption)

            vm.retry(setOf(first.key))
            advanceUntilIdle()
            assertEquals(listOf("first", "first"), telegram.sentTargets)
            assertEquals(listOf("Morgen!", "Morgen!"), telegram.sentCaptions)
            assertTrue(vm.state.value.showAfterSend)
        }

    @Test
    fun askShowsTheSheetAndKeepEndsThePost() =
        runTest(mainDispatcher.dispatcher) {
            val vm = readyViewModel(settings = Settings(afterSend = AfterSend.ASK))
            advanceUntilIdle()
            vm.send()
            advanceUntilIdle()
            assertTrue(vm.state.value.showAfterSend)
            assertFalse(vm.state.value.isComplete)

            vm.choosePhotoAction(AfterSend.KEEP)
            assertEquals(SendResult(1, 0, PhotoResult.KEPT), vm.state.value.result)
            assertTrue(vm.state.value.isComplete)
        }

    @Test
    fun keepSettingEndsThePostWithoutAnotherTap() =
        runTest(mainDispatcher.dispatcher) {
            val vm = readyViewModel(settings = Settings(afterSend = AfterSend.KEEP))
            advanceUntilIdle()
            vm.send()
            advanceUntilIdle()
            assertFalse(vm.state.value.showAfterSend)
            assertTrue(vm.state.value.isComplete)
        }

    @Test
    fun deleteSettingAsksAndroidOnceAndWaitsForTheAnswer() =
        runTest(mainDispatcher.dispatcher) {
            val vm = readyViewModel(settings = Settings(afterSend = AfterSend.DELETE))
            advanceUntilIdle()
            vm.send()
            advanceUntilIdle()
            assertEquals(PhotoAction.DELETE, vm.state.value.photoRequest)
            vm.onPhotoRequestShown()
            assertNull(vm.state.value.photoRequest)
            assertFalse(vm.state.value.isComplete)

            vm.onPhotoActionResult(approved = true)
            assertEquals(SendResult(1, 0, PhotoResult.DELETED), vm.state.value.result)
        }

    @Test
    fun aRefusedDeletionKeepsThePhotoAndEndsThePost() =
        runTest(mainDispatcher.dispatcher) {
            val vm = readyViewModel(settings = Settings(afterSend = AfterSend.DELETE))
            advanceUntilIdle()
            vm.send()
            advanceUntilIdle()
            vm.onPhotoActionResult(approved = false)
            assertEquals(SendResult(1, 0, PhotoResult.KEPT), vm.state.value.result)
        }

    @Test
    fun moveSettingMovesAfterConsentIntoTheConfiguredFolder() =
        runTest(mainDispatcher.dispatcher) {
            val repository = FakePhotoRepository()
            val knownPhoto = photo()
            val vm =
                readyViewModel(
                    settings = Settings(afterSend = AfterSend.MOVE, moveFolder = "Pictures/Archive/"),
                    repository = repository,
                    photo = knownPhoto,
                )
            advanceUntilIdle()
            vm.send()
            advanceUntilIdle()
            assertEquals(PhotoAction.MOVE, vm.state.value.photoRequest)
            assertTrue(repository.moveCalls.isEmpty())

            vm.onPhotoActionResult(approved = true)
            advanceUntilIdle()
            assertEquals(listOf(knownPhoto to "Pictures/Archive/"), repository.moveCalls)
            assertEquals(
                PhotoResult.MOVED,
                vm.state.value.result
                    ?.photo,
            )
        }

    @Test
    fun aSharedPhotoOutsideTheGalleryIsNeverTouched() =
        runTest(mainDispatcher.dispatcher) {
            val vm = readyViewModel(settings = Settings(afterSend = AfterSend.DELETE), photo = null)
            advanceUntilIdle()
            vm.send()
            advanceUntilIdle()
            assertNull(vm.state.value.photoRequest)
            assertTrue(vm.state.value.isComplete)
        }

    @Test
    fun defaultsPreselectOverLastSelection() =
        runTest(mainDispatcher.dispatcher) {
            val first = target(Network.TELEGRAM, "a", "Alpha")
            val second = target(Network.WHATSAPP, "b", "Beta")
            val store = settingsStore()
            store.updateSelectedKeys(setOf(second.key))
            store.updateDefaultKeys(setOf(first.key))
            val vm =
                createViewModel(
                    photo = photo(),
                    messengers =
                        listOf(
                            FakeMessenger(Network.TELEGRAM, groups = listOf(first)),
                            FakeMessenger(Network.WHATSAPP, groups = listOf(second)),
                        ),
                    store = store,
                )

            advanceUntilIdle()

            assertEquals(
                listOf(true, false),
                vm.state.value.targets
                    .sortedBy { it.target.title }
                    .map { it.selected },
            )
            assertEquals(
                listOf(true, false),
                vm.state.value.targets
                    .sortedBy { it.target.title }
                    .map { it.isDefault },
            )
        }

    @Test
    fun withoutDefaultsTheLastSelectionPreselects() =
        runTest(mainDispatcher.dispatcher) {
            val first = target(Network.TELEGRAM, "a", "Alpha")
            val store = settingsStore()
            store.updateSelectedKeys(setOf(first.key))
            val vm =
                createViewModel(
                    photo = photo(),
                    messengers = listOf(FakeMessenger(Network.TELEGRAM, groups = listOf(first))),
                    store = store,
                )

            advanceUntilIdle()

            val targets = vm.state.value.targets
            val row = targets.single()
            assertTrue(row.selected)
            assertFalse(row.isDefault)
        }

    @Test
    fun ticksSurviveStarringAndSavingAList() =
        runTest(mainDispatcher.dispatcher) {
            val first = target(Network.TELEGRAM, "a", "Alpha")
            val second = target(Network.TELEGRAM, "b", "Beta")
            val store = settingsStore()
            val vm =
                createViewModel(
                    photo = photo(),
                    messengers = listOf(FakeMessenger(Network.TELEGRAM, groups = listOf(first, second))),
                    store = store,
                )
            advanceUntilIdle()

            vm.setSelected(setOf(first.key), false)
            vm.setSelected(setOf(second.key), true)
            store.toggleDefaultKey(first.key)
            advanceUntilIdle()

            assertEquals(
                listOf(false, true),
                vm.state.value.targets
                    .map { it.selected },
            )
            assertTrue(
                vm.state.value.targets
                    .first { it.target.key == first.key }
                    .isDefault,
            )

            store.saveRecipientList("Morgen", setOf(second.key))
            advanceUntilIdle()

            assertEquals(
                listOf(false, true),
                vm.state.value.targets
                    .map { it.selected },
            )
            assertEquals(1, vm.state.value.settings.recipientLists.size)
        }

    @Test
    fun listChipTicksAndUnticksItsAvailableTargets() =
        runTest(mainDispatcher.dispatcher) {
            val first = target(Network.TELEGRAM, "a", "Alpha")
            val second = target(Network.WHATSAPP, "b", "Beta")
            val third = target(Network.TELEGRAM, "c", "Gamma")
            val store = settingsStore()
            store.saveRecipientList("Morgen", setOf(first.key, second.key))
            val vm =
                createViewModel(
                    photo = photo(),
                    messengers =
                        listOf(
                            FakeMessenger(Network.TELEGRAM, groups = listOf(first, third)),
                            FakeMessenger(Network.WHATSAPP, groups = listOf(second)),
                        ),
                    store = store,
                )
            advanceUntilIdle()
            val listId =
                store
                    .current()
                    .recipientLists
                    .single()
                    .id

            vm.tapListChip(listId)
            assertEquals(
                listOf(true, true, false),
                vm.state.value.targets
                    .map { it.selected },
            )

            vm.tapListChip(listId)
            assertEquals(
                listOf(false, false, false),
                vm.state.value.targets
                    .map { it.selected },
            )
        }

    @Test
    fun overlappingListsKeepSharedTargetsWhenOneTurnsOff() =
        runTest(mainDispatcher.dispatcher) {
            val first = target(Network.TELEGRAM, "a", "Alpha")
            val second = target(Network.TELEGRAM, "b", "Beta")
            val third = target(Network.TELEGRAM, "c", "Gamma")
            val store = settingsStore()
            store.saveRecipientList("A", setOf(first.key, second.key))
            store.saveRecipientList("B", setOf(second.key, third.key))
            val vm =
                createViewModel(
                    photo = photo(),
                    messengers = listOf(FakeMessenger(Network.TELEGRAM, groups = listOf(first, second, third))),
                    store = store,
                )
            advanceUntilIdle()
            val (listA, listB) = store.current().recipientLists

            vm.tapListChip(listA.id)
            vm.tapListChip(listB.id)
            assertEquals(
                listOf(true, true, true),
                vm.state.value.targets
                    .map { it.selected },
            )

            vm.tapListChip(listA.id)
            assertEquals(
                listOf(false, true, true),
                vm.state.value.targets
                    .map { it.selected },
            )

            vm.tapListChip(listB.id)
            assertEquals(
                listOf(false, false, false),
                vm.state.value.targets
                    .map { it.selected },
            )
        }

    @Test
    fun missingMembersStayStoredAndOnlyAvailableOnesToggle() =
        runTest(mainDispatcher.dispatcher) {
            val first = target(Network.TELEGRAM, "a", "Alpha")
            val store = settingsStore()
            store.saveRecipientList("Morgen", setOf(first.key, "TELEGRAM:gone"))
            val vm =
                createViewModel(
                    photo = photo(),
                    messengers = listOf(FakeMessenger(Network.TELEGRAM, groups = listOf(first))),
                    store = store,
                )
            advanceUntilIdle()
            val listId =
                store
                    .current()
                    .recipientLists
                    .single()
                    .id

            vm.tapListChip(listId)

            assertTrue(
                vm.state.value.targets
                    .single()
                    .selected,
            )
            assertEquals(
                setOf(first.key, "TELEGRAM:gone"),
                store
                    .current()
                    .recipientLists
                    .single()
                    .keys,
            )
        }

    @Test
    fun retryKeepsTicksOfKnownRowsAndPreselectsNewOnes() =
        runTest(mainDispatcher.dispatcher) {
            val first = target(Network.TELEGRAM, "a", "Alpha")
            val second = target(Network.TELEGRAM, "b", "Beta")
            val messenger = FakeMessenger(Network.TELEGRAM, groups = listOf(first, second))
            val store = settingsStore()
            store.updateSelectedKeys(setOf(first.key))
            val vm = createViewModel(photo = photo(), messengers = listOf(messenger), store = store)
            advanceUntilIdle()
            vm.setSelected(setOf(first.key), false)
            vm.setSelected(setOf(second.key), true)

            messenger.groups = listOf(first, second, target(Network.TELEGRAM, "c", "Gamma"))
            vm.retryGroups(Network.TELEGRAM)
            advanceUntilIdle()

            assertEquals(
                listOf(false, true, false),
                vm.state.value.targets
                    .map { it.selected },
            )
        }

    @Test
    fun selectionChangesAreIgnoredWhileSending() =
        runTest(mainDispatcher.dispatcher) {
            val first = target(Network.TELEGRAM, "a", "Alpha")
            val second = target(Network.TELEGRAM, "b", "Beta")
            val gate = CompletableDeferred<Unit>()
            val slow =
                object : Messenger {
                    override val network = Network.TELEGRAM

                    override suspend fun isLinked(): Boolean = true

                    override suspend fun listGroups(): List<ChatTarget> = listOf(first, second)

                    override suspend fun sendPhoto(
                        target: ChatTarget,
                        jpeg: File,
                        caption: String,
                    ): SendOutcome {
                        gate.await()
                        return SendOutcome.Sent
                    }
                }
            val store = settingsStore()
            store.updateSelectedKeys(setOf(first.key))
            store.saveRecipientList("Morgen", setOf(second.key))
            val vm = createViewModel(photo = photo(), messengers = listOf(slow), store = store)
            advanceUntilIdle()
            val listId =
                store
                    .current()
                    .recipientLists
                    .single()
                    .id

            vm.send()
            advanceUntilIdle()
            assertTrue(vm.state.value.isSending)

            vm.setSelected(setOf(second.key), true)
            vm.tapListChip(listId)
            assertFalse(
                vm.state.value.targets
                    .first { it.target.key == second.key }
                    .selected,
            )

            gate.complete(Unit)
            advanceUntilIdle()
            assertFalse(vm.state.value.isSending)
        }

    @Test
    fun bulkSelectionTouchesOnlyTheGivenKeys() =
        runTest(mainDispatcher.dispatcher) {
            val first = target(Network.TELEGRAM, "a", "Alpha")
            val second = target(Network.TELEGRAM, "b", "Beta")
            val third = target(Network.TELEGRAM, "c", "Gamma")
            val vm =
                createViewModel(
                    photo = photo(),
                    messengers = listOf(FakeMessenger(Network.TELEGRAM, groups = listOf(first, second, third))),
                )
            advanceUntilIdle()

            vm.setSelected(setOf(first.key, second.key), true)
            assertEquals(
                listOf(true, true, false),
                vm.state.value.targets
                    .map { it.selected },
            )

            vm.setSelected(setOf(second.key, third.key), false)
            assertEquals(
                listOf(true, false, false),
                vm.state.value.targets
                    .map { it.selected },
            )
        }

    private fun ComposeViewModel.tapListChip(listId: String) =
        edit { state -> state.withListToggled(state.settings.recipientLists.first { it.id == listId }) }

    @Test
    fun accountLimitIsEnforcedBeforePreparingAndDoubleTapSendsOnlyOnce() =
        runTest(mainDispatcher.dispatcher) {
            val server = target(Network.MASTODON, "1", "Profile")
            val channel = target(Network.DISCORD, "2", "Test")
            val hooks = FakeMessenger(Network.DISCORD, groups = listOf(channel))
            val mastodon =
                object : Messenger by FakeMessenger(Network.MASTODON, groups = listOf(server)) {
                    override suspend fun captionLimit() = 23
                }
            val vm = createViewModel(photo(), listOf(mastodon, hooks))
            advanceUntilIdle()
            vm.setSelected(setOf(channel.key, server.key), true)
            vm.setCaption("https://example.org/long/url!")
            assertEquals(
                24,
                vm.state.value
                    .captionErrors()
                    .single()
                    .count,
            )
            vm.send()
            advanceUntilIdle()
            assertTrue(hooks.sentTargets.isEmpty())
            vm.setCaption("https://example.org/long/url")
            assertTrue(canStartSending(vm.state.value))
            vm.setCaption("a".repeat(301))
            vm.setSelected(setOf(server.key), false)
            assertTrue(canStartSending(vm.state.value))
            vm.send()
            vm.send()
            advanceUntilIdle()
            assertEquals(listOf(channel.id), hooks.sentTargets)
        }

    @Test
    fun aBrokenLinkedAccountDoesNotBlockOtherNetworks() =
        runTest(mainDispatcher.dispatcher) {
            val server =
                object : Messenger by FakeMessenger(Network.MASTODON) {
                    override suspend fun listGroups(): List<ChatTarget> = throw SocialException(SocialError.STORE)
                }
            val group = target(Network.TELEGRAM, "1", "Test")
            val working = FakeMessenger(Network.TELEGRAM, groups = listOf(group))
            val vm = createViewModel(photo(), listOf(server, working, FakeMessenger(Network.DISCORD, linked = false)))
            advanceUntilIdle()
            val broken =
                vm.state.value.messengers
                    .first()
            assertEquals(true, broken.isLinked)
            assertTrue(broken.hasError)
            assertEquals(SocialError.STORE.messageRes, broken.errorRes)
            assertEquals(
                false,
                vm.state.value.messengers
                    .last()
                    .isLinked,
            )
            vm.setSelected(setOf(group.key), true)
            assertTrue(canStartSending(vm.state.value))
        }

    private suspend fun readyViewModel(
        settings: Settings = Settings(),
        repository: FakePhotoRepository = FakePhotoRepository(),
        photo: Photo? = photo(),
    ): ComposeViewModel {
        val group = target(Network.TELEGRAM, "one", "One")
        val store = settingsStore()
        store.updateAfterSend(settings.afterSend)
        store.updateMoveFolder(settings.moveFolder)
        store.updateSelectedKeys(setOf(group.key))
        return createViewModel(
            photo = photo,
            messengers = listOf(FakeMessenger(Network.TELEGRAM, groups = listOf(group))),
            store = store,
            repository = repository,
        )
    }

    private fun createViewModel(
        photo: Photo?,
        messengers: List<Messenger>,
        store: SettingsStore = settingsStore(),
        repository: FakePhotoRepository = FakePhotoRepository(),
    ): ComposeViewModel =
        ComposeViewModel(
            post = NewPost(testUri("content://test/photo"), photo),
            messengers = messengers,
            photoRepository = repository,
            settingsStore = store,
        )

    private fun settingsStore(): SettingsStore {
        val file = Files.createTempDirectory("multiposter-vm").resolve("settings.json").toFile()
        return SettingsStore(file, CoroutineScope(SupervisorJob() + mainDispatcher.dispatcher))
    }

    private fun target(
        network: Network,
        id: String,
        title: String,
    ) = ChatTarget(network, id, title)

    private fun photo() = Photo(1, testUri("content://media/images/1"), "photo.jpg", 1)

    private fun testUri(value: String): Uri = TestUri(value)
}
