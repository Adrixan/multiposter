package org.aufner.multiposter.messenger

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.runTest
import org.aufner.multiposter.R
import org.aufner.multiposter.TestDispatcherRule
import org.aufner.multiposter.domain.ChatTarget
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.SendOutcome
import org.aufner.multiposter.domain.TargetKind
import org.aufner.multiposter.fakes.FakeSignalClient
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import java.io.File
import java.nio.file.Files
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit

class SignalAccountTest {
    @get:Rule val main = TestDispatcherRule()
    private val fake = FakeSignalClient()
    private val account = SignalAccount(File("signal"), { _, _ -> fake }, main.dispatcher)
    private val messenger = GoSignalMessenger(account) { it.toString() }

    @Test
    fun mapsFailuresWithoutRetryingThePostOrReturningRawText() =
        runTest(main.dispatcher) {
            val cases =
                mapOf(
                    "bad_input" to SignalError.BAD_INPUT,
                    "not_linked" to SignalError.NOT_LINKED,
                    "already_linked" to SignalError.ALREADY_LINKED,
                    "store" to SignalError.STORE,
                    "closed" to SignalError.CLOSED,
                    "timeout" to SignalError.TIMEOUT,
                    "network" to SignalError.NETWORK,
                    "upload" to SignalError.UPLOAD,
                    "send" to SignalError.SEND,
                    "partial" to SignalError.PARTIAL,
                    "maybe_delivered" to SignalError.MAYBE_DELIVERED,
                    "remote_logout_failed" to SignalError.REMOTE_LOGOUT_FAILED,
                    "link_expired" to SignalError.LINK_EXPIRED,
                    "link_canceled" to SignalError.LINK_CANCELED,
                    "link_network" to SignalError.LINK_NETWORK,
                    "link_rejected" to SignalError.LINK_REJECTED,
                    "link_outdated" to SignalError.LINK_OUTDATED,
                    "link_unknown" to SignalError.LINK_UNKNOWN,
                    "unexpected partial" to SignalError.UNKNOWN,
                )
            for ((token, error) in cases) {
                fake.failure = signalError(token)
                val failure = runCatching { messenger.isLinked() }.exceptionOrNull() as SignalException
                assertEquals(error, failure.kind)
                assertFalse(failure.message.orEmpty().contains(token))
                val target = ChatTarget(Network.SIGNAL, "1", "A")
                val result = messenger.sendPhoto(target, File("photo"), "text")
                val uncertain = token in listOf("network", "timeout", "unexpected partial")
                val resource = if (uncertain) R.string.signal_uncertain else error.messageRes
                val unclear = uncertain || token in listOf("maybe_delivered", "partial")
                assertEquals(SendOutcome.Failed(resource.toString(), unclear), result)
            }
            assertEquals(cases.size, fake.sends)
            assertEquals(cases.size * 2, fake.closes)
        }

    @Test
    fun preservesChatKindsKeysAndSuccessfulSend() =
        runTest(main.dispatcher) {
            assertFalse(messenger.isLinked())
            fake.linked = true
            assertTrue(messenger.isLinked())
            val rows = messenger.listGroups()
            assertEquals(listOf("SIGNAL:1", "SIGNAL:2"), rows.map { it.key })
            assertEquals(listOf(TargetKind.GROUP, TargetKind.CHAT), rows.map { it.kind })
            assertEquals(SendOutcome.Sent, messenger.sendPhoto(rows.last(), File("photo"), "caption"))
            assertEquals(1, fake.sends)
            assertFalse(account.unlink())
            assertFalse(fake.linked)
            assertEquals(5, fake.closes)
        }

    @Test
    fun onlyRemoteLogoutFailureCountsAsLocalSuccess() =
        runTest(main.dispatcher) {
            fake.failure = SignalError.REMOTE_LOGOUT_FAILED
            assertTrue(account.unlink())
            fake.failure = SignalError.STORE
            val error = runCatching { account.unlink() }.exceptionOrNull() as SignalException
            assertEquals(SignalError.STORE, error.kind)
            assertEquals(2, fake.closes)
        }

    @Test
    fun cancellingABlockingWaitClosesOnceBeforeTheNextClientOpens() =
        runBlocking {
            val waiting = CountDownLatch(1)
            val closed = CountDownLatch(1)
            val blocking =
                object : FakeSignalClient() {
                    override suspend fun waitLinked() {
                        waiting.countDown()
                        check(closed.await(10, TimeUnit.SECONDS))
                    }

                    override fun close() {
                        super.close()
                        closed.countDown()
                    }
                }
            var opens = 0
            val locked =
                SignalAccount(File("signal"), { path, name ->
                    assertEquals(File("signal", "signal.db").absolutePath, path)
                    assertEquals("Multiposter", name)
                    if (opens++ == 0) blocking else fake.also { check(blocking.closes == 1) }
                })
            val link = launch(Dispatchers.Default) { locked.link {} }
            assertTrue(waiting.await(5, TimeUnit.SECONDS))
            val send = async { locked.sendPhoto("1", "file", "caption") }
            val logout = async { locked.unlink() }
            kotlinx.coroutines.yield()
            assertEquals(1, opens)
            link.cancelAndJoin()
            send.await()
            assertFalse(logout.await())
            assertEquals(1, fake.sends)
            assertEquals(1, fake.logouts)
            assertEquals(1, blocking.closes)
            assertEquals(2, fake.closes)
        }

    @Test
    fun closeFailureDoesNotTurnConfirmedSendIntoFailure() =
        runTest(main.dispatcher) {
            val noisyClose =
                object : FakeSignalClient() {
                    override fun close() {
                        super.close()
                        error("close failed")
                    }
                }
            val safeAccount = SignalAccount(File("signal"), { _, _ -> noisyClose }, main.dispatcher)
            val safeMessenger = GoSignalMessenger(safeAccount) { it.toString() }
            val result = safeMessenger.sendPhoto(ChatTarget(Network.SIGNAL, "1", "A"), File("photo"), "caption")
            assertEquals(SendOutcome.Sent, result)
            assertEquals(1, noisyClose.sends)
            assertEquals(1, noisyClose.closes)
        }

    @Test
    fun cancelledBlockingWaitThrowingSignalErrorPropagatesCancellation() =
        runBlocking {
            val waiting = CountDownLatch(1)
            val closed = CountDownLatch(1)
            val cancelling =
                object : FakeSignalClient() {
                    override suspend fun waitLinked() {
                        waiting.countDown()
                        check(closed.await(10, TimeUnit.SECONDS))
                        throw SignalException(SignalError.LINK_CANCELED)
                    }

                    override fun close() {
                        super.close()
                        closed.countDown()
                    }
                }
            val locked = SignalAccount(File("signal"), { _, _ -> cancelling })
            var caughtSignalError = false
            val job =
                launch(Dispatchers.Default) {
                    try {
                        locked.link {}
                    } catch (_: SignalException) {
                        caughtSignalError = true
                    }
                }
            assertTrue(waiting.await(5, TimeUnit.SECONDS))
            job.cancelAndJoin()
            assertFalse(caughtSignalError)
            assertEquals(1, cancelling.closes)
        }

    @Test
    fun resetDeletesTheDatabaseWithoutOpeningIt() =
        runTest(main.dispatcher) {
            val directory = Files.createTempDirectory("signal-reset").resolve("signal").toFile()
            directory.mkdirs()
            directory.resolve("signal.db").writeText("damaged")
            directory.resolve("signal.db-wal").writeText("damaged")
            val damaged =
                SignalAccount(directory, { _, _ -> throw SignalException(SignalError.STORE) }, main.dispatcher)
            val failure = runCatching { damaged.unlink() }.exceptionOrNull() as SignalException
            assertEquals(SignalError.STORE, failure.kind)
            assertTrue(directory.exists())
            damaged.reset()
            assertFalse(directory.exists())
        }
}
