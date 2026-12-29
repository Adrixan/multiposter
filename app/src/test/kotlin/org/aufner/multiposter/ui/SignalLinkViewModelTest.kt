package org.aufner.multiposter.ui

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.aufner.multiposter.R
import org.aufner.multiposter.TestDispatcherRule
import org.aufner.multiposter.domain.ChatTarget
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.TargetKind
import org.aufner.multiposter.fakes.FakeSignalClient
import org.aufner.multiposter.messenger.GoSignalMessenger
import org.aufner.multiposter.messenger.KeepAliveState
import org.aufner.multiposter.messenger.PairingKeepAlive
import org.aufner.multiposter.messenger.SignalAccount
import org.aufner.multiposter.messenger.SignalError
import org.aufner.multiposter.messenger.SignalException
import org.aufner.multiposter.settings.SettingsStore
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

@OptIn(ExperimentalCoroutinesApi::class)
class SignalLinkViewModelTest {
    @get:Rule val main = TestDispatcherRule()

    @get:Rule val cache = TemporaryFolder()

    private val service = SignalKeepAlive()
    private var fake = FakeSignalClient()
    private val account by lazy { SignalAccount(cache.root, { _, _ -> fake }, main.dispatcher) }
    private val model by lazy {
        SignalLinkViewModel(account, service, {
            SignalShare(cache.root) { _, output ->
                output.write(1)
                true
            }
        }, main.dispatcher)
    }

    @Test
    fun qrHasAtLeastFourWhiteModulesOnEachSide() {
        val matrix = signalMatrix("sgnl://linkdevice?uuid=test")
        val rectangle = requireNotNull(matrix.enclosingRectangle)
        val left = rectangle[0]
        val top = rectangle[1]
        val width = rectangle[2]
        val height = rectangle[3]
        // The top-left finder pattern starts with seven consecutive black modules.
        val module = (left until matrix.width).takeWhile { matrix[it, top] }.size / 7
        assertTrue(module > 0)
        val borders = listOf(left, top, matrix.width - left - width, matrix.height - top - height)
        assertTrue(borders.all { it >= 4 * module })
        assertEquals(width, height)
    }

    @Test
    fun rotationKeepsOneCodeAndConfirmationRemovesItsShare() =
        runTest(main.dispatcher) {
            model.enter()
            runCurrent()
            val waiting = model.state.value as SignalLinkState.Waiting
            assertEquals(KeepAliveState.RUNNING, model.background.value)
            assertFalse(cache.root.resolve("signal-qr").exists())
            val file = requireNotNull(model.share(waiting))
            assertTrue(file.isFile)
            assertEquals(cache.root.resolve("signal-qr"), file.parentFile)
            model.enter()
            runCurrent()
            assertEquals(waiting, model.state.value)
            assertEquals(file, model.share(waiting))
            assertEquals(1, fake.links)
            fake.confirmation.complete(Unit)
            runCurrent()
            assertEquals(SignalLinkState.Linked, model.state.value)
            assertFalse(file.exists())
            assertNull(model.share(waiting))
            assertEquals(KeepAliveState.STOPPED, model.background.value)
            assertEquals(1, fake.closes)
        }

    @Test
    fun newCodeCancelsOldWaitAndLeavingRemovesBothFiles() =
        runTest(main.dispatcher) {
            model.enter()
            runCurrent()
            val first = model.state.value as SignalLinkState.Waiting
            val oldFile = requireNotNull(model.share(first))
            val oldClient = fake
            fake = FakeSignalClient()
            model.newCode()
            runCurrent()
            assertEquals(1, oldClient.closes)
            assertFalse(oldFile.exists())
            oldClient.confirmation.complete(Unit)
            runCurrent()
            val next = model.state.value as SignalLinkState.Waiting
            val nextFile = requireNotNull(model.share(next))
            assertNotEquals(oldFile, nextFile)
            assertNull(model.share(first))
            assertEquals(KeepAliveState.RUNNING, model.background.value)
            model.leave()
            runCurrent()
            assertEquals(1, fake.closes)
            assertFalse(nextFile.exists())
            assertEquals(KeepAliveState.STOPPED, model.background.value)
            assertEquals(SignalLinkState.Starting, model.state.value)
        }

    @Test
    fun minuteDeadlineRetiresImageEvenWhileTheBridgeIsStillWaiting() =
        runTest(main.dispatcher) {
            model.enter()
            runCurrent()
            val file = requireNotNull(model.share(model.state.value as SignalLinkState.Waiting))
            advanceTimeBy(59999)
            assertTrue(file.isFile)
            advanceTimeBy(1)
            runCurrent()
            fake.confirmation.completeExceptionally(SignalException(SignalError.TIMEOUT))
            runCurrent()
            assertEquals(SignalLinkState.Expired, model.state.value)
            assertFalse(file.exists())
            model.leave()
            runCurrent()
        }

    @Test
    fun eachProvisioningFailureClearsTheCodeAndStopsTheService() =
        runTest(main.dispatcher) {
            for (error in SignalError.entries.filter { it.token.startsWith("link_") }) {
                fake = FakeSignalClient()
                model.newCode()
                runCurrent()
                val file = requireNotNull(model.share(model.state.value as SignalLinkState.Waiting))
                fake.confirmation.completeExceptionally(SignalException(error))
                runCurrent()
                if (error == SignalError.LINK_EXPIRED) {
                    assertEquals(SignalLinkState.Expired, model.state.value)
                } else {
                    assertEquals(error.messageRes, (model.state.value as SignalLinkState.Failed).message)
                }
                assertFalse(file.exists())
                assertEquals(KeepAliveState.STOPPED, model.background.value)
                assertEquals(1, fake.closes)
            }
        }

    @Test
    fun shareFailureDeletesPartialFileAndStartupPurgesOnlyOldQrFiles() {
        val code = SignalCode("sgnl://linkdevice?uuid=test")
        val failed = SignalShare(cache.root) { _, _ -> false }
        assertNull(failed.write(code))
        val directory = cache.root.resolve("signal-qr")
        assertTrue(directory.listFiles().orEmpty().isEmpty())
        val old = directory.resolve("old.png").apply { writeText("old") }
        val other = cache.newFile("unrelated.png")
        val current = requireNotNull(SignalShare(cache.root) { _, _ -> true }.write(code))
        SignalShare.clearStale(cache.root)
        assertFalse(old.exists())
        assertTrue(current.exists())
        assertTrue(other.exists())
    }

    @Test
    fun settingsSurfaceStoreDamageAndLocalOnlyUnlink() =
        runTest(main.dispatcher) {
            val file = cache.newFile("settings.json")
            file.writeText("""{"caption":"Hallo","selectedKeys":["WHATSAPP:1","DISCORD:2"]}""")
            val store = SettingsStore(file, backgroundScope)
            val messenger = GoSignalMessenger(account) { it.toString() }
            val settings = SettingsViewModel(store, listOf(messenger), { account.reset() }) { account.unlink() }
            fake.failure = SignalError.STORE
            settings.refreshLinkStates()
            runCurrent()
            assertNull(settings.state.value.linkStates[Network.SIGNAL])
            assertEquals(setOf(Network.SIGNAL), settings.state.value.damaged)
            assertEquals(R.string.signal_store, settings.state.value.errors[Network.SIGNAL])
            fake.failure = null
            fake.linked = true
            settings.refreshLinkStates()
            runCurrent()
            assertEquals(true, settings.state.value.linkStates[Network.SIGNAL])
            fake.failure = SignalError.REMOTE_LOGOUT_FAILED
            settings.unlink(Network.SIGNAL)
            settings.unlink(Network.SIGNAL)
            runCurrent()
            assertEquals(1, fake.logouts)
            assertEquals(false, settings.state.value.linkStates[Network.SIGNAL])
            assertEquals(setOf(Network.SIGNAL), settings.state.value.localOnlyNetworks)
            assertEquals(setOf("WHATSAPP:1", "DISCORD:2"), store.current().selectedKeys)
            assertTrue(captionErrors("x".repeat(5000), setOf(Network.SIGNAL), 500).isEmpty())
        }

    @Test
    fun targetFiltersMatchSignalGroupsAndChats() {
        val group = TargetUiState(ChatTarget(Network.SIGNAL, "g1", "Familie", TargetKind.GROUP))
        val chat = TargetUiState(ChatTarget(Network.SIGNAL, "c1", "Notiz", TargetKind.CHAT))
        val other = TargetUiState(ChatTarget(Network.WHATSAPP, "w1", "Familie", TargetKind.GROUP))
        val onlySignal = TargetFilter(networks = setOf(Network.SIGNAL))
        assertTrue(matchesTargetFilters(group, "", onlySignal))
        assertTrue(matchesTargetFilters(chat, "", onlySignal))
        assertFalse(matchesTargetFilters(other, "", onlySignal))
        val onlySignalChats = TargetFilter(networks = setOf(Network.SIGNAL), kinds = setOf(TargetKind.CHAT))
        assertFalse(matchesTargetFilters(group, "", onlySignalChats))
        assertTrue(matchesTargetFilters(chat, "", onlySignalChats))
    }
}

private class SignalKeepAlive : PairingKeepAlive {
    override val state = MutableStateFlow(KeepAliveState.STOPPED)
    private var attempt = 0

    override fun start(): Int {
        state.value = KeepAliveState.RUNNING
        return ++attempt
    }

    override fun stop(attempt: Int) {
        if (attempt == this.attempt) state.value = KeepAliveState.STOPPED
    }
}
