package org.aufner.multiposter.messenger

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.runTest
import org.aufner.multiposter.TestDispatcherRule
import org.aufner.multiposter.domain.ChatTarget
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.SendOutcome
import org.aufner.multiposter.domain.TargetKind
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import java.io.File
import java.nio.file.Files

@OptIn(ExperimentalCoroutinesApi::class)
class GoMessengersTest {
    @get:Rule
    val mainDispatcher = TestDispatcherRule()

    @Test
    fun bothGroupListsAreParsedAndSortedCaseInsensitively() =
        runTest(mainDispatcher.dispatcher) {
            val telegramClient = FakeTelegramClient().apply { groups = GROUPS }
            val telegram = telegramAccount(telegramClient)
            telegram.saveManualApp(12345, "0123456789abcdef0123456789abcdef")
            val whatsappClient = FakeWhatsAppClient().apply { groups = GROUPS }
            val whatsapp =
                WhatsAppAccount(
                    Files.createTempDirectory("messenger-wa").toFile(),
                    { _, _ -> whatsappClient },
                    mainDispatcher.dispatcher,
                )

            assertEquals(
                listOf("alpha", "Beta", "zulu"),
                GoTelegramMessenger(telegram, REASONS).listGroups().map { it.title },
            )
            assertEquals(
                listOf(Network.TELEGRAM, Network.TELEGRAM, Network.TELEGRAM),
                GoTelegramMessenger(telegram, REASONS).listGroups().map { it.network },
            )
            assertEquals(
                listOf("alpha", "Beta", "zulu"),
                GoWhatsAppMessenger(whatsapp, REASONS).listGroups().map { it.title },
            )
        }

    @Test
    fun sendErrorsMapToShortGermanReasonsWithoutExceptionText() =
        runTest(mainDispatcher.dispatcher) {
            val telegramClient = FakeTelegramClient()
            val telegram = telegramAccount(telegramClient)
            telegram.saveManualApp(12345, "0123456789abcdef0123456789abcdef")
            val messenger = GoTelegramMessenger(telegram, REASONS)
            val target = ChatTarget(Network.TELEGRAM, "group-id", "Group")
            val jpeg = File("private-path.jpg")

            telegramClient.sentError = MessengerException(MessengerError.NOT_AUTHORIZED)
            assertEquals(SendOutcome.Failed(REASONS.notLinked), messenger.sendPhoto(target, jpeg, "secret caption"))
            telegramClient.sentError = MessengerException(MessengerError.TIMEOUT)
            assertEquals(
                SendOutcome.Failed(REASONS.unclear, uncertain = true),
                messenger.sendPhoto(target, jpeg, "secret caption"),
            )
            telegramClient.sentError = MessengerException(MessengerError.NOT_SENT)
            assertEquals(SendOutcome.Failed(REASONS.notSent), messenger.sendPhoto(target, jpeg, "secret caption"))
            telegramClient.sentError = MessengerException(MessengerError.OTHER)
            val failed = messenger.sendPhoto(target, jpeg, "secret caption") as SendOutcome.Failed
            assertEquals(REASONS.unclear, failed.reason)
            assertTrue("secret" !in failed.reason)

            val whatsappClient = FakeWhatsAppClient()
            val whatsapp =
                GoWhatsAppMessenger(
                    WhatsAppAccount(
                        Files.createTempDirectory("messenger-wa-send").toFile(),
                        { _, _ -> whatsappClient },
                        mainDispatcher.dispatcher,
                    ),
                    REASONS,
                )
            val whatsappTarget = ChatTarget(Network.WHATSAPP, "group-id", "Group")
            whatsappClient.sentError = MessengerException(MessengerError.NOT_LINKED)
            assertEquals(
                SendOutcome.Failed(REASONS.notLinked),
                whatsapp.sendPhoto(whatsappTarget, jpeg, "secret caption"),
            )
            whatsappClient.sentError = MessengerException(MessengerError.TIMEOUT)
            assertEquals(
                SendOutcome.Failed(REASONS.unclear, uncertain = true),
                whatsapp.sendPhoto(whatsappTarget, jpeg, "secret caption"),
            )
        }

    @Test
    fun cancellationIsRethrownInsteadOfConvertedToSendFailure() =
        runTest(mainDispatcher.dispatcher) {
            val telegramClient = FakeTelegramClient().apply { sentError = CancellationException("cancelled") }
            val telegram = telegramAccount(telegramClient)
            telegram.saveManualApp(12345, "0123456789abcdef0123456789abcdef")
            val messenger = GoTelegramMessenger(telegram, REASONS)

            var wasCancelled = false
            try {
                messenger.sendPhoto(ChatTarget(Network.TELEGRAM, "id", "title"), File("x.jpg"), "caption")
            } catch (_: CancellationException) {
                wasCancelled = true
            }
            assertTrue(wasCancelled)
        }

    @Test
    fun kindsParseWithGroupAsDefault() =
        runTest(mainDispatcher.dispatcher) {
            val client =
                FakeTelegramClient().apply {
                    groups = """[{"id":"u:1:2","title":"Anna","kind":"chat"},{"id":"c:1","title":"Gruppe"}]"""
                }
            val telegram = telegramAccount(client)
            telegram.saveManualApp(12345, "0123456789abcdef0123456789abcdef")

            val targets = GoTelegramMessenger(telegram, REASONS).listGroups()

            assertEquals(listOf(TargetKind.CHAT, TargetKind.GROUP), targets.map { it.kind })
        }

    private fun telegramAccount(client: FakeTelegramClient): TelegramAccount =
        TelegramAccount(
            Files.createTempDirectory("messenger-tg").toFile(),
            { _, _, _ -> client },
            { FakeMyOrgClient() },
            mainDispatcher.dispatcher,
        )

    private companion object {
        const val GROUPS = """[{"id":"z","title":"zulu"},{"id":"a","title":"alpha"},{"id":"b","title":"Beta"}]"""
        val REASONS = SendFailureReasons("Nicht verknüpft", "Nicht gesendet", "Vielleicht schon angekommen")
    }
}
