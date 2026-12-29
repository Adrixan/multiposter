package org.aufner.multiposter.ui

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import org.aufner.multiposter.TestDispatcherRule
import org.aufner.multiposter.messenger.FakeMyOrgClient
import org.aufner.multiposter.messenger.FakeTelegramClient
import org.aufner.multiposter.messenger.FakeWhatsAppClient
import org.aufner.multiposter.messenger.KeepAliveAttempts
import org.aufner.multiposter.messenger.KeepAliveState
import org.aufner.multiposter.messenger.MessengerError
import org.aufner.multiposter.messenger.MessengerException
import org.aufner.multiposter.messenger.MyOrgClient
import org.aufner.multiposter.messenger.PairingKeepAlive
import org.aufner.multiposter.messenger.TelegramAccount
import org.aufner.multiposter.messenger.TelegramCredentials
import org.aufner.multiposter.messenger.WhatsAppAccount
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import java.nio.file.Files

@OptIn(ExperimentalCoroutinesApi::class)
class LinkViewModelsTest {
    @get:Rule
    val mainDispatcher = TestDispatcherRule()

    @Test
    fun telegramMyOrgLoginAndPasswordStepsCompleteInOrder() =
        runTest(mainDispatcher.dispatcher) {
            val telegramClient = FakeTelegramClient(needsPassword = true)
            val myOrg = FakeMyOrgClient()
            val account =
                TelegramAccount(
                    Files.createTempDirectory("telegram-link").toFile(),
                    { _, _, _ -> telegramClient },
                    { myOrg },
                    mainDispatcher.dispatcher,
                )
            val viewModel = TelegramLinkViewModel(account)
            advanceUntilIdle()

            viewModel.setPhone("+431234567")
            viewModel.submitPhone()
            advanceUntilIdle()
            assertEquals(TelegramLinkStep.MY_ORG_CODE, viewModel.state.value.step)

            viewModel.setCode("myorg-code")
            viewModel.submitMyOrgCode()
            advanceUntilIdle()
            assertEquals(TelegramLinkStep.LOGIN_CODE, viewModel.state.value.step)

            viewModel.setCode("login-code")
            viewModel.submitLoginCode()
            advanceUntilIdle()
            assertEquals(TelegramLinkStep.PASSWORD, viewModel.state.value.step)

            viewModel.setPassword("secret")
            viewModel.submitPassword()
            advanceUntilIdle()
            assertEquals(TelegramLinkStep.DONE, viewModel.state.value.step)
            assertEquals("", viewModel.state.value.password)
        }

    @Test
    fun existingTelegramCredentialsSkipMyOrgAndManualFormCanContinue() =
        runTest(mainDispatcher.dispatcher) {
            val account =
                TelegramAccount(
                    Files.createTempDirectory("telegram-existing").toFile(),
                    { _, _, _ -> FakeTelegramClient() },
                    { error("my.telegram.org should not be used") },
                    mainDispatcher.dispatcher,
                )
            account.saveManualApp(12345, "0123456789abcdef0123456789abcdef")
            val viewModel = TelegramLinkViewModel(account)
            advanceUntilIdle()
            viewModel.setPhone("+431234567")
            viewModel.submitPhone()
            advanceUntilIdle()
            assertEquals(TelegramLinkStep.LOGIN_CODE, viewModel.state.value.step)

            viewModel.showManualForm()
            viewModel.setManualCredentials("12345", "0123456789abcdef0123456789abcdef")
            viewModel.submitManualCredentials()
            advanceUntilIdle()
            assertEquals(TelegramLinkStep.LOGIN_CODE, viewModel.state.value.step)
        }

    @Test
    fun telegramAndWhatsappFailuresExposeOnlySafeErrorKinds() =
        runTest(mainDispatcher.dispatcher) {
            val failedMyOrg =
                object : MyOrgClient {
                    override fun requestCode(phone: String): Unit = throw MessengerException(MessengerError.BAD_PHONE)

                    override fun login(code: String): Unit = error("not reached")

                    override fun fetchApp(): TelegramCredentials = error("not reached")

                    override fun diagnosis(): String = ""

                    override fun close() = Unit
                }
            val telegram =
                TelegramLinkViewModel(
                    TelegramAccount(
                        Files.createTempDirectory("telegram-error").toFile(),
                        { _, _, _ -> FakeTelegramClient() },
                        { failedMyOrg },
                        mainDispatcher.dispatcher,
                    ),
                )
            advanceUntilIdle()
            telegram.setPhone("+1")
            telegram.submitPhone()
            advanceUntilIdle()
            assertEquals(MessengerError.BAD_PHONE, telegram.state.value.error)
            assertTrue(!telegram.state.value.isLoading)

            val whatsappClient =
                FakeWhatsAppClient().apply {
                    pairError = MessengerException(MessengerError.BAD_PHONE)
                }
            val whatsapp =
                WhatsAppLinkViewModel(
                    WhatsAppAccount(
                        Files.createTempDirectory("whatsapp-error").toFile(),
                        { _, _ -> whatsappClient },
                        mainDispatcher.dispatcher,
                    ),
                    FakeKeepAlive(),
                    "app",
                )
            whatsapp.setPhone("+1")
            whatsapp.startPairing()
            advanceUntilIdle()
            assertEquals(WhatsAppLinkStep.PHONE, whatsapp.state.value.step)
            assertEquals(MessengerError.BAD_PHONE, whatsapp.state.value.error)
            assertTrue(!whatsapp.state.value.isLoading)
        }

    private fun whatsappViewModel(
        client: FakeWhatsAppClient,
        keepAlive: FakeKeepAlive,
    ) = WhatsAppLinkViewModel(
        WhatsAppAccount(
            Files.createTempDirectory("whatsapp-link").toFile(),
            { _, _ -> client },
            mainDispatcher.dispatcher,
        ),
        keepAlive,
        "Multiposter test",
    ).apply { setPhone("+43 660 1234567") }

    @Test
    fun whatsappKeepsAppAliveOnlyWhilePairing() =
        runTest(mainDispatcher.dispatcher) {
            val keepAlive = FakeKeepAlive()
            val client = FakeWhatsAppClient()
            val viewModel = whatsappViewModel(client, keepAlive)
            assertEquals(0, keepAlive.starts)

            viewModel.startPairing()
            assertTrue(viewModel.state.value.isLoading)
            advanceUntilIdle()

            assertEquals(WhatsAppLinkStep.DONE, viewModel.state.value.step)
            assertEquals("436601234567", client.pairedPhone)
            assertEquals(1, keepAlive.starts)
            assertEquals(1, keepAlive.stops)

            viewModel.cancelPairing()
            assertEquals(WhatsAppLinkStep.PHONE, viewModel.state.value.step)
        }

    @Test
    fun whatsappShowsNewCodeWhenAsked() =
        runTest(mainDispatcher.dispatcher) {
            val client = FakeWhatsAppClient()
            client.waitErrors += MessengerException(MessengerError.WHATSAPP_REFRESH)
            client.waitErrors +=
                MessengerException(MessengerError.WHATSAPP_DISCONNECTED, diagnosis = "reason=disconnected")
            val keepAlive = FakeKeepAlive()
            val viewModel = whatsappViewModel(client, keepAlive)
            val codes = mutableListOf<String>()
            val collector =
                backgroundScope.launch(UnconfinedTestDispatcher(testScheduler)) {
                    viewModel.state.collect { if (it.isNewCode) codes += it.pairCode }
                }

            viewModel.startPairing()
            advanceUntilIdle()
            collector.cancel()

            assertEquals(1, client.refreshCount)
            assertEquals(2, client.waitCount)
            assertEquals(listOf("WXYZ-9876"), codes)
            val state = viewModel.state.value
            assertEquals(MessengerError.WHATSAPP_DISCONNECTED, state.error)
            assertEquals(WhatsAppLinkStep.PHONE, state.step)
            assertEquals("", state.pairCode)
            assertEquals(
                "Multiposter test\nbackground service: running\nerror=WHATSAPP_DISCONNECTED\nreason=disconnected",
                state.diagnosis,
            )
            assertEquals(1, keepAlive.stops)
        }

    @Test
    fun whatsappEarlierLinkCountsAsDone() =
        runTest(mainDispatcher.dispatcher) {
            val client = FakeWhatsAppClient()
            client.pairError = MessengerException(MessengerError.WHATSAPP_ALREADY_LINKED)
            val viewModel = whatsappViewModel(client, FakeKeepAlive())

            viewModel.startPairing()
            advanceUntilIdle()

            assertEquals(WhatsAppLinkStep.DONE, viewModel.state.value.step)
            assertNull(viewModel.state.value.error)
        }

    private fun screensDuringPairing(keepAlive: FakeKeepAlive): List<WhatsAppLinkUiState> {
        val screens = mutableListOf<WhatsAppLinkUiState>()
        runTest(mainDispatcher.dispatcher) {
            val viewModel = whatsappViewModel(FakeWhatsAppClient(), keepAlive)
            backgroundScope.launch(UnconfinedTestDispatcher(testScheduler)) {
                viewModel.state.collect { if (it.step == WhatsAppLinkStep.PAIRING) screens += it }
            }
            viewModel.startPairing()
            advanceUntilIdle()
            assertEquals(WhatsAppLinkStep.DONE, viewModel.state.value.step)
        }
        return screens
    }

    @Test
    fun whatsappCodeSaysWhetherAppStaysConnected() {
        assertTrue(screensDuringPairing(FakeKeepAlive()).all { it.staysConnected })
        listOf(KeepAliveState.START_REFUSED, KeepAliveState.FOREGROUND_REFUSED, null).forEach { answer ->
            val screens = screensDuringPairing(FakeKeepAlive(answer))
            assertTrue("$answer", screens.isNotEmpty() && screens.none { it.staysConnected })
        }
    }

    @Test
    fun whatsappScreenFollowsLateServiceTimeout() =
        runTest(mainDispatcher.dispatcher) {
            val keepAlive = FakeKeepAlive()
            val client = FakeWhatsAppClient()
            client.waitErrors += MessengerException(MessengerError.WHATSAPP_REFRESH)
            client.waitErrors += MessengerException(MessengerError.WHATSAPP_DISCONNECTED)
            client.onWait = { keepAlive.state.value = KeepAliveState.TIMED_OUT }
            val viewModel = whatsappViewModel(client, keepAlive)
            val protection = mutableListOf<Boolean>()
            backgroundScope.launch(UnconfinedTestDispatcher(testScheduler)) {
                viewModel.state.collect { if (it.isNewCode) protection += it.staysConnected }
            }

            viewModel.startPairing()
            advanceUntilIdle()

            assertEquals(false, protection.last())
            val diagnosis = viewModel.state.value.diagnosis
            assertTrue(diagnosis!!.contains("background service: timed out"))
        }

    @Test
    fun keepAliveIgnoresAnswersForEarlierAttempts() {
        val attempts = KeepAliveAttempts()
        val first = attempts.begin()
        attempts.report(first, KeepAliveState.RUNNING)
        val second = attempts.begin()
        attempts.report(first, KeepAliveState.RUNNING)
        assertEquals(KeepAliveState.REQUESTED, attempts.state.value)
        assertFalse(attempts.isCurrent(first))

        attempts.report(second, KeepAliveState.RUNNING)
        attempts.ended(first)
        assertEquals(KeepAliveState.RUNNING, attempts.state.value)
        attempts.report(second, KeepAliveState.TIMED_OUT)
        attempts.ended(second)
        assertEquals(KeepAliveState.TIMED_OUT, attempts.state.value)
    }

    @Test
    fun whatsappRestartStopsOldServiceBeforeStartingAgain() =
        runTest(mainDispatcher.dispatcher) {
            val keepAlive = FakeKeepAlive()
            val client = FakeWhatsAppClient()
            val viewModel = whatsappViewModel(client, keepAlive)
            client.onWait = viewModel::startPairing // a second tap while the first pairing waits

            viewModel.startPairing()
            advanceUntilIdle()

            assertEquals(listOf("start", "stop", "start", "stop"), keepAlive.calls)
            assertEquals(KeepAliveState.STOPPED, keepAlive.state.value)
            assertEquals(WhatsAppLinkStep.DONE, viewModel.state.value.step)
        }

    @Test
    fun builtInAppSkipsMyOrgAndRetryAfterWrongCodeOrPasswordKeepsSameStep() =
        runTest(mainDispatcher.dispatcher) {
            val telegramClient =
                FakeTelegramClient(needsPassword = true).apply {
                    signInError = MessengerException(MessengerError.CODE_INVALID)
                    passwordError = MessengerException(MessengerError.PASSWORD_INVALID)
                }
            val account =
                TelegramAccount(
                    Files.createTempDirectory("telegram-builtin-vm").toFile(),
                    { _, _, _ -> telegramClient },
                    { error("my.telegram.org should not be used") },
                    mainDispatcher.dispatcher,
                    builtInApp = TelegramCredentials(99999, "fedcba9876543210fedcba9876543210"),
                )
            val viewModel = TelegramLinkViewModel(account)
            advanceUntilIdle()

            assertTrue(viewModel.state.value.appIsSetUp)
            assertEquals(TelegramLinkStep.PHONE, viewModel.state.value.step)

            viewModel.setPhone("+436601234567")
            viewModel.submitPhone()
            advanceUntilIdle()
            assertEquals(TelegramLinkStep.LOGIN_CODE, viewModel.state.value.step)
            assertEquals(1, telegramClient.requestedPhones.size)

            viewModel.setCode("00000")
            viewModel.submitLoginCode()
            advanceUntilIdle()
            assertEquals(TelegramLinkStep.LOGIN_CODE, viewModel.state.value.step)
            assertEquals(MessengerError.CODE_INVALID, viewModel.state.value.error)
            assertTrue(!viewModel.state.value.isLoading)

            telegramClient.signInError = null
            viewModel.setCode("12345")
            assertEquals(null, viewModel.state.value.error)
            viewModel.submitLoginCode()
            advanceUntilIdle()
            assertEquals(TelegramLinkStep.PASSWORD, viewModel.state.value.step)
            assertEquals(1, telegramClient.requestedPhones.size)

            viewModel.setPassword("wrong")
            viewModel.submitPassword()
            advanceUntilIdle()
            assertEquals(TelegramLinkStep.PASSWORD, viewModel.state.value.step)
            assertEquals(MessengerError.PASSWORD_INVALID, viewModel.state.value.error)
            assertTrue(!viewModel.state.value.isLoading)

            telegramClient.passwordError = null
            viewModel.setPassword("right")
            assertEquals(null, viewModel.state.value.error)
            viewModel.submitPassword()
            advanceUntilIdle()
            assertEquals(TelegramLinkStep.DONE, viewModel.state.value.step)
            assertEquals(1, telegramClient.requestedPhones.size)
            assertEquals(listOf("00000", "12345"), telegramClient.loginCodes)
            assertEquals(listOf("wrong", "right"), telegramClient.passwords)
        }

    @Test
    fun myOrgFetchRetryReusesSessionAndKeepsStoredPairOnTelegramLoginCodeFailure() =
        runTest(mainDispatcher.dispatcher) {
            val telegramClient =
                FakeTelegramClient().apply {
                    requestCodeError = MessengerException(MessengerError.TOO_MANY_TRIES)
                }
            val myOrg =
                FakeMyOrgClient().apply {
                    fetchError =
                        MessengerException(
                            MessengerError.MYORG_UNAVAILABLE,
                            diagnosis = "step=apps_get\nstatus=200",
                        )
                }
            val account =
                TelegramAccount(
                    Files.createTempDirectory("telegram-myorg-vm-retry").toFile(),
                    { _, _, _ -> telegramClient },
                    { myOrg },
                    mainDispatcher.dispatcher,
                )
            val viewModel = TelegramLinkViewModel(account)
            advanceUntilIdle()

            viewModel.setPhone("+436601234567")
            viewModel.submitPhone()
            advanceUntilIdle()
            assertEquals(TelegramLinkStep.MY_ORG_CODE, viewModel.state.value.step)

            viewModel.setCode("web-code")
            viewModel.submitMyOrgCode()
            advanceUntilIdle()
            assertEquals(TelegramLinkStep.MY_ORG_APP_RETRY, viewModel.state.value.step)
            assertTrue(viewModel.state.value.myOrgLoggedIn)
            assertEquals(MessengerError.MYORG_UNAVAILABLE, viewModel.state.value.error)
            assertEquals("step=apps_get\nstatus=200", viewModel.state.value.diagnosis)
            assertEquals(0, myOrg.closeCount)

            myOrg.fetchError = null
            viewModel.submitMyOrgCode()
            advanceUntilIdle()
            assertEquals(1, myOrg.requestedPhones.size)
            assertEquals(1, myOrg.loggedInCodes.size)
            assertEquals(2, myOrg.fetchCount)
            assertEquals(1, myOrg.closeCount)
            assertTrue(viewModel.state.value.appIsSetUp)
            assertTrue(viewModel.state.value.usedMyOrg)
            assertFalse(viewModel.state.value.myOrgLoggedIn)
            assertEquals(TelegramLinkStep.PHONE, viewModel.state.value.step)
            assertEquals(MessengerError.TOO_MANY_TRIES, viewModel.state.value.error)
            assertEquals("+436601234567", viewModel.state.value.phone)

            telegramClient.requestCodeError = null
            viewModel.submitPhone()
            advanceUntilIdle()
            assertEquals(1, myOrg.requestedPhones.size)
            assertEquals(TelegramLinkStep.LOGIN_CODE, viewModel.state.value.step)
            assertTrue(viewModel.state.value.usedMyOrg)
        }

    @Test
    fun myOrgSignedOutAndManualFallbackCloseSession() =
        runTest(mainDispatcher.dispatcher) {
            val myOrg =
                FakeMyOrgClient().apply {
                    fetchError = MessengerException(MessengerError.MYORG_SIGNED_OUT)
                }
            val account =
                TelegramAccount(
                    Files.createTempDirectory("telegram-myorg-signedout").toFile(),
                    { _, _, _ -> FakeTelegramClient() },
                    { myOrg },
                    mainDispatcher.dispatcher,
                )
            val viewModel = TelegramLinkViewModel(account)
            advanceUntilIdle()

            viewModel.setPhone("+436601234567")
            viewModel.submitPhone()
            advanceUntilIdle()
            viewModel.setCode("web-code")
            viewModel.submitMyOrgCode()
            advanceUntilIdle()

            assertEquals(TelegramLinkStep.PHONE, viewModel.state.value.step)
            assertFalse(viewModel.state.value.myOrgLoggedIn)
            assertEquals(MessengerError.MYORG_SIGNED_OUT, viewModel.state.value.error)
            assertEquals(1, myOrg.closeCount)

            val myOrg2 =
                FakeMyOrgClient().apply {
                    fetchError = MessengerException(MessengerError.MYORG_NETWORK)
                }
            val vm2 =
                TelegramLinkViewModel(
                    TelegramAccount(
                        Files.createTempDirectory("telegram-myorg-manual").toFile(),
                        { _, _, _ -> FakeTelegramClient() },
                        { myOrg2 },
                        mainDispatcher.dispatcher,
                    ),
                )
            advanceUntilIdle()
            vm2.setPhone("+436601234567")
            vm2.submitPhone()
            advanceUntilIdle()
            vm2.setCode("web-code")
            vm2.submitMyOrgCode()
            advanceUntilIdle()
            assertEquals(TelegramLinkStep.MY_ORG_APP_RETRY, vm2.state.value.step)
            assertEquals(0, myOrg2.closeCount)

            vm2.showManualForm()
            advanceUntilIdle()
            assertEquals(TelegramLinkStep.MANUAL_APP, vm2.state.value.step)
            assertFalse(vm2.state.value.myOrgLoggedIn)
            assertNull(vm2.state.value.diagnosis)
            assertEquals(1, myOrg2.closeCount)
        }
}

private class FakeKeepAlive(
    private val answer: KeepAliveState? = KeepAliveState.RUNNING,
) : PairingKeepAlive {
    var starts = 0
    var stops = 0
    val calls = mutableListOf<String>()
    override val state = MutableStateFlow(KeepAliveState.STOPPED)

    override fun start(): Int {
        calls += "start"
        state.value = answer ?: KeepAliveState.REQUESTED
        return ++starts
    }

    override fun stop(attempt: Int) {
        calls += "stop"
        stops++
        if (attempt == starts) state.value = KeepAliveState.STOPPED
    }
}
