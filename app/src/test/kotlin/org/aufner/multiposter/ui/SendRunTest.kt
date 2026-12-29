package org.aufner.multiposter.ui

import android.net.TestUri
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import org.aufner.multiposter.TestDispatcherRule
import org.aufner.multiposter.domain.ChatTarget
import org.aufner.multiposter.domain.Messenger
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.Photo
import org.aufner.multiposter.domain.SendOutcome
import org.aufner.multiposter.fakes.FakeMessenger
import org.aufner.multiposter.fakes.FakePhotoRepository
import org.aufner.multiposter.settings.SettingsStore
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import java.io.File
import java.io.IOException
import java.nio.file.Files

/** What a post does when something is slow, missing, stopped or broken. */
@OptIn(ExperimentalCoroutinesApi::class)
class SendRunTest {
    @get:Rule
    val mainDispatcher = TestDispatcherRule()

    private val alpha = ChatTarget(Network.TELEGRAM, "a", "Alpha")
    private val beta = ChatTarget(Network.TELEGRAM, "b", "Beta")
    private val gamma = ChatTarget(Network.WHATSAPP, "c", "Gamma")

    /** Answers the recipient list or a post only when the test opens the gate. */
    private class SlowMessenger(
        private val inner: FakeMessenger,
        val listGate: CompletableDeferred<Unit> = CompletableDeferred(Unit),
        val sendGate: CompletableDeferred<Unit> = CompletableDeferred(Unit),
    ) : Messenger by inner {
        override suspend fun listGroups(): List<ChatTarget> {
            listGate.await()
            return inner.listGroups()
        }

        override suspend fun sendPhoto(
            target: ChatTarget,
            jpeg: File,
            caption: String,
        ): SendOutcome {
            sendGate.await()
            return inner.sendPhoto(target, jpeg, caption)
        }
    }

    @Test
    fun aPreselectedNetworkThatStillLoadsHoldsTheSendButton() =
        runTest(mainDispatcher.dispatcher) {
            val whatsapp = FakeMessenger(Network.WHATSAPP, groups = listOf(gamma))
            val slow = SlowMessenger(whatsapp, listGate = CompletableDeferred())
            val store = store(alpha.key, gamma.key)
            val telegram = FakeMessenger(Network.TELEGRAM, groups = listOf(alpha))
            val vm = viewModel(listOf(telegram, slow), store)
            advanceUntilIdle()

            assertEquals(SendBlock.NETWORK_MISSING, sendBlock(vm.state.value))
            vm.send()
            advanceUntilIdle()
            assertTrue(telegram.sentTargets.isEmpty())

            slow.listGate.complete(Unit)
            advanceUntilIdle()
            assertNull(sendBlock(vm.state.value))
            vm.send()
            advanceUntilIdle()
            assertEquals(listOf("a"), telegram.sentTargets)
            assertEquals(listOf("c"), whatsapp.sentTargets)
        }

    @Test
    fun sendingWithoutABrokenNetworkRemembersItsRecipients() =
        runTest(mainDispatcher.dispatcher) {
            val broken =
                object : Messenger by FakeMessenger(Network.WHATSAPP) {
                    override suspend fun listGroups(): List<ChatTarget> = throw IOException("offline")
                }
            val store = store(alpha.key, gamma.key)
            val telegram = FakeMessenger(Network.TELEGRAM, groups = listOf(alpha))
            val vm = viewModel(listOf(telegram, broken), store)
            advanceUntilIdle()
            val missing = vm.state.value.missingRecipients()
            assertEquals(mapOf(Network.WHATSAPP to 1), missing.mapKeys { it.key.network })

            vm.send(withoutMissing = true)
            advanceUntilIdle()
            assertEquals(listOf("a"), telegram.sentTargets)
            assertEquals(setOf(alpha.key, gamma.key), store.current().selectedKeys)
        }

    @Test
    fun stoppingFinishesTheCurrentPostAndSkipsTheRest() =
        runTest(mainDispatcher.dispatcher) {
            val telegram = FakeMessenger(Network.TELEGRAM, groups = listOf(alpha, beta))
            val slow = SlowMessenger(telegram, sendGate = CompletableDeferred())
            val vm = viewModel(listOf(slow), store(alpha.key, beta.key))
            advanceUntilIdle()
            vm.send()
            advanceUntilIdle()
            vm.stopSending()
            assertTrue(vm.state.value.isStopping)
            slow.sendGate.complete(Unit)
            advanceUntilIdle()

            assertEquals(listOf("a"), telegram.sentTargets)
            val skipped = failedTargets(vm.state.value).single()
            assertEquals(beta.key, skipped.target.key)
            assertTrue(skipped.retryable)
            assertFalse(skipped.uncertain)

            vm.retry(setOf(beta.key))
            advanceUntilIdle()
            assertEquals(listOf("a", "b"), telegram.sentTargets)
        }

    @Test
    fun aStoppedRetryKeepsTheEarlierDoubt() =
        runTest(mainDispatcher.dispatcher) {
            val telegram = FakeMessenger(Network.TELEGRAM, groups = listOf(alpha, beta))
            listOf("a", "b").forEach {
                telegram.outcomes[it] = ArrayDeque(listOf(SendOutcome.Failed("unklar", uncertain = true)))
            }
            val slow = SlowMessenger(telegram)
            val vm = viewModel(listOf(slow), store(alpha.key, beta.key))
            advanceUntilIdle()
            vm.send()
            advanceUntilIdle()
            assertEquals(2, failedTargets(vm.state.value).size)

            vm.retry(setOf(alpha.key, beta.key))
            vm.stopSending()
            advanceUntilIdle()
            assertEquals(listOf("a", "b"), telegram.sentTargets)
            assertTrue(failedTargets(vm.state.value).all { it.uncertain && it.failureReason == "unklar" })
        }

    @Test
    fun allFailedPostsAreRetriedTogether() =
        runTest(mainDispatcher.dispatcher) {
            val telegram = FakeMessenger(Network.TELEGRAM, groups = listOf(alpha, beta))
            listOf("a", "b").forEach { telegram.outcomes[it] = ArrayDeque(listOf(SendOutcome.Failed("x"))) }
            val vm = viewModel(listOf(telegram), store(alpha.key, beta.key))
            advanceUntilIdle()
            vm.send()
            advanceUntilIdle()
            vm.retry(failedTargets(vm.state.value).mapTo(mutableSetOf()) { it.target.key })
            advanceUntilIdle()
            assertEquals(listOf("a", "b", "a", "b"), telegram.sentTargets)
            assertTrue(vm.state.value.showAfterSend)
        }

    @Test
    fun aRunWithFailuresCanBeEnded() =
        runTest(mainDispatcher.dispatcher) {
            val telegram = FakeMessenger(Network.TELEGRAM, groups = listOf(alpha))
            telegram.outcomes["a"] = ArrayDeque(listOf(SendOutcome.Failed("x")))
            val vm = viewModel(listOf(telegram), store(alpha.key))
            advanceUntilIdle()
            vm.setCaption("Morgen!")
            vm.send()
            advanceUntilIdle()
            assertFalse(vm.state.value.isComplete)
            vm.conclude()
            assertEquals(SendResult(0, 1, null), vm.state.value.result)
        }

    @Test
    fun aPhotoThatCannotBePreparedSendsNothingAndStaysEditable() =
        runTest(mainDispatcher.dispatcher) {
            val telegram = FakeMessenger(Network.TELEGRAM, groups = listOf(alpha))
            val photos = FakePhotoRepository().apply { prepareError = IOException("broken") }
            val vm = viewModel(listOf(telegram), store(alpha.key), photos)
            advanceUntilIdle()
            vm.send()
            advanceUntilIdle()
            assertTrue(vm.state.value.prepareFailed)
            assertTrue(telegram.sentTargets.isEmpty())

            photos.prepareError = null
            vm.setCaption("Neu")
            assertFalse(vm.state.value.prepareFailed)
            vm.send()
            advanceUntilIdle()
            assertEquals(listOf("Neu"), telegram.sentCaptions)
        }

    @Test
    fun theNextPhotoStartsWithTheUnsentTextAndRecipients() =
        runTest(mainDispatcher.dispatcher) {
            val telegram = FakeMessenger(Network.TELEGRAM, groups = listOf(alpha, beta))
            val store = store(alpha.key)
            val first = viewModel(listOf(telegram), store)
            advanceUntilIdle()
            assertNull(first.state.value.unsentDraft())
            first.setCaption("Morgen!")
            assertEquals(ComposeDraft("Morgen!", null), first.state.value.unsentDraft())
            first.setSelected(setOf(beta.key), true)
            val draft = first.state.value.unsentDraft()

            val second = viewModel(listOf(telegram), store, draft = draft)
            advanceUntilIdle()
            assertEquals("Morgen!", second.state.value.caption)
            assertEquals(setOf(alpha.key, beta.key), second.state.value.selectedKeys)
        }

    private suspend fun store(vararg selected: String): SettingsStore {
        val file = Files.createTempDirectory("multiposter-run").resolve("settings.json").toFile()
        val store = SettingsStore(file, CoroutineScope(SupervisorJob() + mainDispatcher.dispatcher))
        store.updateSelectedKeys(selected.toSet())
        return store
    }

    private fun viewModel(
        messengers: List<Messenger>,
        store: SettingsStore,
        photos: FakePhotoRepository = FakePhotoRepository(),
        draft: ComposeDraft? = null,
    ): ComposeViewModel {
        val uri = TestUri("content://media/images/1")
        return ComposeViewModel(NewPost(uri, Photo(1, uri, "photo.jpg", 1), draft), messengers, photos, store)
    }
}
