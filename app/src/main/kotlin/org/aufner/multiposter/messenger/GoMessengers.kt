package org.aufner.multiposter.messenger

import kotlinx.coroutines.CancellationException
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import org.aufner.multiposter.domain.ChatTarget
import org.aufner.multiposter.domain.Messenger
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.SendOutcome
import org.aufner.multiposter.domain.TargetKind
import java.io.File

data class SendFailureReasons(
    val notLinked: String,
    val notSent: String,
    val unclear: String,
)

class GoTelegramMessenger(
    private val account: TelegramAccount,
    private val reasons: SendFailureReasons,
) : Messenger {
    override val network = Network.TELEGRAM

    override suspend fun isLinked(): Boolean = account.hasApp() && account.authorized()

    override suspend fun listGroups(): List<ChatTarget> = parseGroups(account.groupsJSON(), network)

    override suspend fun sendPhoto(
        target: ChatTarget,
        jpeg: File,
        caption: String,
    ): SendOutcome =
        send(reasons) {
            account.sendPhoto(target.id, jpeg.absolutePath, caption)
        }
}

class GoWhatsAppMessenger(
    private val account: WhatsAppAccount,
    private val reasons: SendFailureReasons,
) : Messenger {
    override val network = Network.WHATSAPP

    override suspend fun isLinked(): Boolean = account.linked()

    override suspend fun listGroups(): List<ChatTarget> = parseGroups(account.groupsJSON(), network)

    override suspend fun sendPhoto(
        target: ChatTarget,
        jpeg: File,
        caption: String,
    ): SendOutcome =
        send(reasons) {
            account.sendPhoto(target.id, jpeg.absolutePath, caption)
        }
}

private suspend fun send(
    reasons: SendFailureReasons,
    block: suspend () -> Unit,
): SendOutcome =
    try {
        block()
        SendOutcome.Sent
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (exception: MessengerException) {
        when (exception.kind) {
            MessengerError.NOT_AUTHORIZED, MessengerError.NOT_LINKED -> SendOutcome.Failed(reasons.notLinked)
            MessengerError.NOT_SENT, MessengerError.TOO_MANY_TRIES -> SendOutcome.Failed(reasons.notSent)
            else -> SendOutcome.Failed(reasons.unclear, uncertain = true)
        }
    } catch (_: Exception) {
        SendOutcome.Failed(reasons.unclear, uncertain = true)
    }

internal fun parseGroups(
    json: String,
    network: Network,
): List<ChatTarget> =
    Json
        .decodeFromString<List<BridgeGroup>>(json)
        .map { ChatTarget(network, it.id, it.title, if (it.kind == "chat") TargetKind.CHAT else TargetKind.GROUP) }
        .sortedWith(compareBy(String.CASE_INSENSITIVE_ORDER) { it.title })

@Serializable
private data class BridgeGroup(
    val id: String,
    val title: String,
    val kind: String = "group",
)
