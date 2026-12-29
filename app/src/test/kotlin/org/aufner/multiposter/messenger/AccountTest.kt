package org.aufner.multiposter.messenger

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.async
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withContext
import org.aufner.multiposter.TestDispatcherRule
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import java.io.File
import java.nio.file.Files
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit

@OptIn(ExperimentalCoroutinesApi::class)
class AccountTest {
    @get:Rule
    val mainDispatcher = TestDispatcherRule()

    @Test
    fun telegramMyOrgLoginPasswordAndUnlinkKeepApiCredentials() =
        runTest(mainDispatcher.dispatcher) {
            val directory = Files.createTempDirectory("telegram-account").toFile()
            val clients = mutableListOf<FakeTelegramClient>()
            val myOrg = FakeMyOrgClient()
            val account =
                TelegramAccount(
                    directory,
                    { _, _, _ -> FakeTelegramClient(needsPassword = true).also(clients::add) },
                    { myOrg },
                    mainDispatcher.dispatcher,
                )

            assertFalse(account.hasApp())
            account.requestMyOrgCode("+431234567")
            account.loginMyOrg("myorg-code")
            account.fetchMyOrgApp()
            assertTrue(account.hasApp())
            account.requestLoginCode("+431234567")
            assertEquals(TelegramSignInResult.NEEDS_PASSWORD, account.signIn("login-code"))
            account.checkPassword("password")
            account.unlink()

            assertEquals(listOf("+431234567"), myOrg.requestedPhones)
            assertEquals(listOf("myorg-code"), myOrg.loggedInCodes)
            assertEquals(1, myOrg.fetchCount)
            assertEquals(1, myOrg.closeCount)
            assertEquals(1, clients.single().logoutCount)
            assertEquals(1, clients.single().closeCount)
            assertTrue(account.hasApp())
            assertTrue(File(directory, "app.json").isFile)
        }

    @Test
    fun myOrgSessionStaysOpenAcrossFetchFailureAndClosesOnSuccessOrCancel() =
        runTest(mainDispatcher.dispatcher) {
            val myOrg =
                FakeMyOrgClient().apply {
                    fetchError = MessengerException(MessengerError.MYORG_NETWORK)
                }
            val account =
                TelegramAccount(
                    Files.createTempDirectory("telegram-myorg-retry").toFile(),
                    { _, _, _ -> FakeTelegramClient() },
                    { myOrg },
                    mainDispatcher.dispatcher,
                )

            account.requestMyOrgCode("+431234567")
            account.loginMyOrg("myorg-code")
            var failed = false
            try {
                account.fetchMyOrgApp()
            } catch (e: MessengerException) {
                failed = e.kind == MessengerError.MYORG_NETWORK
            }
            assertTrue(failed)
            assertEquals(0, myOrg.closeCount)

            myOrg.fetchError = null
            account.fetchMyOrgApp()
            assertEquals(1, myOrg.closeCount)
            assertEquals(1, myOrg.loggedInCodes.size)
            assertEquals(2, myOrg.fetchCount)

            val myOrg2 = FakeMyOrgClient()
            val account2 =
                TelegramAccount(
                    Files.createTempDirectory("telegram-myorg-cancel").toFile(),
                    { _, _, _ -> FakeTelegramClient() },
                    { myOrg2 },
                    mainDispatcher.dispatcher,
                )
            account2.requestMyOrgCode("+431234567")
            account2.loginMyOrg("myorg-code")
            account2.cancelLinking()
            advanceUntilIdle()
            assertEquals(1, myOrg2.closeCount)
        }

    @Test
    fun manualCredentialsRoundTripAndExistingAppSkipsMyOrg() =
        runTest(mainDispatcher.dispatcher) {
            val directory = Files.createTempDirectory("telegram-manual").toFile()
            val createdWith = mutableListOf<Pair<Long, String>>()
            val account =
                TelegramAccount(
                    directory,
                    { id, hash, _ ->
                        createdWith += id to hash
                        FakeTelegramClient()
                    },
                    { error("my.telegram.org should not be used") },
                    mainDispatcher.dispatcher,
                )

            account.saveManualApp(12345, "0123456789abcdef0123456789abcdef")
            assertTrue(account.hasApp())
            account.requestLoginCode("+431234567")

            assertEquals(listOf(12345L to "0123456789abcdef0123456789abcdef"), createdWith)
            assertTrue(File(directory, "app.json").readText().contains("\"api_id\":12345"))
        }

    @Test
    fun manualCredentialsRejectInvalidValues() =
        runTest(mainDispatcher.dispatcher) {
            val account =
                TelegramAccount(
                    Files.createTempDirectory("telegram-invalid").toFile(),
                    { _, _, _ -> FakeTelegramClient() },
                    { FakeMyOrgClient() },
                    mainDispatcher.dispatcher,
                )

            assertThrows(IllegalArgumentException::class.java) {
                validateTelegramCredentials(0, "0".repeat(32))
            }
            assertThrows(IllegalArgumentException::class.java) {
                validateTelegramCredentials(1, "A".repeat(32))
            }
            var invalid = false
            try {
                account.saveManualApp(1, "bad")
            } catch (_: IllegalArgumentException) {
                invalid = true
            }
            assertTrue(invalid)
        }

    @Test
    fun builtInAppEnablesHasAppDropsStaleAppJsonOnNewLinkAndNeverWritesIt() =
        runTest(mainDispatcher.dispatcher) {
            val directory = Files.createTempDirectory("telegram-builtin").toFile()
            val created = mutableListOf<Pair<Long, FakeTelegramClient>>()
            val builtIn = TelegramCredentials(99999, "fedcba9876543210fedcba9876543210")
            val account =
                TelegramAccount(
                    directory,
                    { id, _, _ -> FakeTelegramClient(needsPassword = true).also { created += id to it } },
                    { error("my.telegram.org should not be used") },
                    mainDispatcher.dispatcher,
                    builtInApp = builtIn,
                )

            assertTrue(account.hasApp())
            account.saveManualApp(11111, "0123456789abcdef0123456789abcdef")
            assertTrue(account.authorized())
            assertEquals(11111L, created.single().first)

            account.requestLoginCode("+431234567")
            assertEquals(1, created.first().second.closeCount)
            assertFalse(File(directory, "app.json").exists())
            assertEquals(2, created.size)
            assertEquals(99999L, created.last().first)

            assertEquals(TelegramSignInResult.NEEDS_PASSWORD, account.signIn("12345"))
            account.checkPassword("secret")
            assertFalse(File(directory, "app.json").exists())

            val restarted =
                TelegramAccount(
                    directory,
                    { id, _, _ -> FakeTelegramClient().also { created += id to it } },
                    { error("my.telegram.org should not be used") },
                    mainDispatcher.dispatcher,
                    builtInApp = builtIn,
                )
            restarted.unlink()
            assertEquals(99999L, created.last().first)
            assertEquals(1, created.last().second.logoutCount)
        }

    @Test
    fun withClientAndUnlinkPreferStoredAppAndFallBackToBuiltIn() =
        runTest(mainDispatcher.dispatcher) {
            val directory = Files.createTempDirectory("telegram-prefer-stored").toFile()
            val createdIds = mutableListOf<Long>()
            val builtIn = TelegramCredentials(99999, "fedcba9876543210fedcba9876543210")
            val account =
                TelegramAccount(
                    directory,
                    { id, _, _ ->
                        createdIds += id
                        FakeTelegramClient()
                    },
                    { error("my.telegram.org should not be used") },
                    mainDispatcher.dispatcher,
                    builtInApp = builtIn,
                )

            account.saveManualApp(11111, "0123456789abcdef0123456789abcdef")
            assertTrue(account.authorized())
            account.unlink()
            assertEquals(listOf(11111L), createdIds)

            File(directory, "app.json").writeText("{not-json")
            val restarted =
                TelegramAccount(
                    directory,
                    { id, _, _ ->
                        createdIds += id
                        FakeTelegramClient()
                    },
                    { error("my.telegram.org should not be used") },
                    mainDispatcher.dispatcher,
                    builtInApp = builtIn,
                )
            assertTrue(restarted.authorized())
            assertEquals(listOf(11111L, 99999L), createdIds)
        }

    @Test
    fun signInAndPasswordErrorsKeepClientAliveForRetry() =
        runTest(mainDispatcher.dispatcher) {
            val client =
                FakeTelegramClient(needsPassword = true).apply {
                    signInError = MessengerException(MessengerError.CODE_INVALID)
                    passwordError = MessengerException(MessengerError.PASSWORD_INVALID)
                }
            var createCount = 0
            val account =
                TelegramAccount(
                    Files.createTempDirectory("telegram-retry").toFile(),
                    { _, _, _ ->
                        createCount++
                        client
                    },
                    { error("my.telegram.org should not be used") },
                    mainDispatcher.dispatcher,
                    builtInApp = TelegramCredentials(99999, "fedcba9876543210fedcba9876543210"),
                )

            account.requestLoginCode("+431234567")
            var codeError: MessengerException? = null
            try {
                account.signIn("00000")
            } catch (failure: MessengerException) {
                codeError = failure
            }
            assertEquals(MessengerError.CODE_INVALID, codeError?.kind)
            assertEquals(0, client.closeCount)

            client.signInError = null
            assertEquals(TelegramSignInResult.NEEDS_PASSWORD, account.signIn("12345"))

            var passwordError: MessengerException? = null
            try {
                account.checkPassword("wrong")
            } catch (failure: MessengerException) {
                passwordError = failure
            }
            assertEquals(MessengerError.PASSWORD_INVALID, passwordError?.kind)
            assertEquals(0, client.closeCount)

            client.passwordError = null
            account.checkPassword("right")
            assertEquals(1, createCount)
        }

    @Test
    fun whatsappPairCancelAndUnlinkOutcomes() =
        runTest(mainDispatcher.dispatcher) {
            val clients = mutableListOf<FakeWhatsAppClient>()
            var logoutError: Exception? = null
            val account =
                WhatsAppAccount(
                    Files.createTempDirectory("whatsapp-account").toFile(),
                    { _, _ -> FakeWhatsAppClient(logoutError).also(clients::add) },
                    mainDispatcher.dispatcher,
                )

            assertEquals("ABCD-1234", account.pairCode("+431234567"))
            assertEquals("431234567", clients.last().pairedPhone)
            account.awaitPaired()
            assertEquals(1, clients.last().waitCount)
            account.cancelPairing()
            advanceUntilIdle()
            assertEquals(1, clients.last().closeCount)

            assertEquals(WhatsAppUnlinkResult.DONE, account.unlink())
            assertEquals(1, clients.last().logoutCount)
            assertEquals(1, clients.last().closeCount)

            logoutError = MessengerException(MessengerError.REMOTE_LOGOUT_FAILED)
            assertEquals(WhatsAppUnlinkResult.LOCAL_ONLY, account.unlink())
            assertEquals(1, clients.last().closeCount)
        }

    @Test
    fun whatsappNewClientWaitsUntilOldOneIsClosedEvenIfClosingFails() =
        runTest(mainDispatcher.dispatcher) {
            val closing = CountDownLatch(1)
            val release = CountDownLatch(1)
            val clients = CopyOnWriteArrayList<FakeWhatsAppClient>()
            val account =
                WhatsAppAccount(
                    Files.createTempDirectory("whatsapp-close").toFile(),
                    { _, _ -> FakeWhatsAppClient().also(clients::add) },
                    Dispatchers.IO,
                )
            assertTrue(account.linked())
            clients.first().onClose = {
                closing.countDown()
                release.await(5, TimeUnit.SECONDS)
                error("socket already gone")
            }

            account.cancelPairing()
            assertTrue(withContext(Dispatchers.IO) { closing.await(2, TimeUnit.SECONDS) })
            val next = async(Dispatchers.IO) { account.linked() }
            withContext(Dispatchers.IO) { Thread.sleep(100) }
            assertEquals(1, clients.size)

            release.countDown()
            assertTrue(next.await())
            assertEquals(2, clients.size)
        }

    @Test
    fun internationalDigitsAcceptsCommonSpellings() {
        listOf("+43 660 1234567", "0043 660 1234567", "43-660-1234567", "+43 (0)660 1234567", "+43 (660) 1234567")
            .forEach { assertEquals(it, "436601234567", internationalDigits(it)) }
        listOf("", "0660 1234567", "+43 660", "+43 660 12a4567", "43+6601234567", "1234567890123456")
            .forEach { assertEquals(it, null, internationalDigits(it)) }
    }

    @Test
    fun whatsappClientIsClosedAndDroppedWhenPairWaitIsCancelled() =
        runTest(mainDispatcher.dispatcher) {
            val entered = CountDownLatch(1)
            val release = CountDownLatch(1)
            val clients = mutableListOf<BlockingWhatsAppClient>()
            val account =
                WhatsAppAccount(
                    Files.createTempDirectory("whatsapp-cancel").toFile(),
                    { _, _ -> BlockingWhatsAppClient(entered, release).also(clients::add) },
                    Dispatchers.IO,
                )
            val pairing = launch(Dispatchers.IO) { account.awaitPaired() }

            assertTrue(withContext(Dispatchers.IO) { entered.await(2, TimeUnit.SECONDS) })
            pairing.cancel()
            pairing.join()

            assertEquals(1, clients.first().closeCount)
            assertTrue(account.linked())
            assertEquals(2, clients.size)
        }

    @Test
    fun whatsappClientIsClosedAndDroppedWhenSendIsCancelled() =
        runTest(mainDispatcher.dispatcher) {
            val entered = CountDownLatch(1)
            val release = CountDownLatch(1)
            val clients = mutableListOf<BlockingWhatsAppClient>()
            val account =
                WhatsAppAccount(
                    Files.createTempDirectory("whatsapp-send-cancel").toFile(),
                    { _, _ -> BlockingWhatsAppClient(entered, release).also(clients::add) },
                    Dispatchers.IO,
                )
            val sending =
                launch(Dispatchers.IO) {
                    account.sendPhoto("group", "image.jpg", "caption")
                }

            assertTrue(withContext(Dispatchers.IO) { entered.await(2, TimeUnit.SECONDS) })
            sending.cancel()
            sending.join()

            assertEquals(1, clients.first().closeCount)
            assertTrue(account.linked())
            assertEquals(2, clients.size)
        }
}

internal class FakeTelegramClient(
    private val needsPassword: Boolean = false,
) : TelegramClient {
    var logoutCount = 0
    var closeCount = 0
    var sentError: Exception? = null
    var requestCodeError: Exception? = null
    var signInError: Exception? = null
    var passwordError: Exception? = null
    var groups = "[]"
    val requestedPhones = mutableListOf<String>()
    val loginCodes = mutableListOf<String>()
    val passwords = mutableListOf<String>()

    override fun requestCode(phone: String) {
        requestedPhones += phone
        requestCodeError?.let { throw it }
    }

    override fun signIn(code: String): Boolean {
        loginCodes += code
        signInError?.let { throw it }
        return needsPassword
    }

    override fun checkPassword(password: String) {
        passwords += password
        passwordError?.let { throw it }
    }

    override fun authorized(): Boolean = true

    override fun groupsJSON(): String = groups

    override fun sendPhoto(
        groupId: String,
        jpegPath: String,
        caption: String,
    ) {
        sentError?.let { throw it }
    }

    override fun logOut() {
        logoutCount++
    }

    override fun close() {
        closeCount++
    }
}

internal class FakeWhatsAppClient(
    private val logoutError: Exception? = null,
) : WhatsAppClient {
    var closeCount = 0
    var logoutCount = 0
    var waitCount = 0
    var sentError: Exception? = null
    var groups = "[]"
    var pairError: Exception? = null
    var pairedPhone: String? = null
    val waitErrors = ArrayDeque<Exception>()
    var refreshCount = 0
    var onWait: (() -> Unit)? = null
    var onClose: (() -> Unit)? = null

    override fun linked(): Boolean = true

    override fun pairCode(phone: String): String {
        pairError?.let { throw it }
        pairedPhone = phone
        return "ABCD-1234"
    }

    override fun refreshPairCode(): String {
        refreshCount++
        return "WXYZ-9876"
    }

    override fun waitPaired() {
        waitCount++
        onWait?.also { onWait = null }?.invoke()
        waitErrors.removeFirstOrNull()?.let { throw it }
    }

    override fun groupsJSON(): String = groups

    override fun sendPhoto(
        groupId: String,
        jpegPath: String,
        caption: String,
    ) {
        sentError?.let { throw it }
    }

    override fun logOut() {
        logoutCount++
        logoutError?.let { throw it }
    }

    override fun close() {
        closeCount++
        onClose?.invoke()
    }
}

private class BlockingWhatsAppClient(
    private val entered: CountDownLatch,
    private val release: CountDownLatch,
) : WhatsAppClient {
    var closeCount = 0

    override fun linked(): Boolean = true

    override fun pairCode(phone: String): String = "ABCD-1234"

    override fun refreshPairCode(): String = "WXYZ-9876"

    override fun waitPaired() {
        entered.countDown()
        release.await(5, TimeUnit.SECONDS)
    }

    override fun groupsJSON(): String = "[]"

    override fun sendPhoto(
        groupId: String,
        jpegPath: String,
        caption: String,
    ) {
        entered.countDown()
        release.await(5, TimeUnit.SECONDS)
    }

    override fun logOut() = Unit

    override fun close() {
        closeCount++
        release.countDown()
    }
}

internal class FakeMyOrgClient : MyOrgClient {
    val requestedPhones = mutableListOf<String>()
    val loggedInCodes = mutableListOf<String>()
    var fetchCount = 0
    var closeCount = 0
    var requestError: Exception? = null
    var loginError: Exception? = null
    var fetchError: Exception? = null
    var diagnosisText = ""

    override fun requestCode(phone: String) {
        requestedPhones += phone
        requestError?.let { throw it }
    }

    override fun login(code: String) {
        loggedInCodes += code
        loginError?.let { throw it }
    }

    override fun fetchApp(): TelegramCredentials {
        fetchCount++
        fetchError?.let { throw it }
        return TelegramCredentials(12345, "0123456789abcdef0123456789abcdef")
    }

    override fun diagnosis(): String = diagnosisText

    override fun close() {
        closeCount++
    }
}
