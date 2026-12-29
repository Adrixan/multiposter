package org.aufner.multiposter.messenger

import androidx.annotation.StringRes
import kotlinx.coroutines.CancellationException
import org.aufner.multiposter.R
import org.aufner.multiposter.domain.ChatTarget
import org.aufner.multiposter.domain.Messenger
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.SendOutcome
import java.io.File

enum class SignalError(
    val token: String,
    @param:StringRes val messageRes: Int,
) {
    BAD_INPUT("bad_input", R.string.signal_input),
    NOT_LINKED("not_linked", R.string.signal_not_linked),
    ALREADY_LINKED("already_linked", R.string.linked),
    STORE("store", R.string.signal_store),
    CLOSED("closed", R.string.signal_closed),
    TIMEOUT("timeout", R.string.send_timeout),
    NETWORK("network", R.string.signal_network),
    UPLOAD("upload", R.string.signal_upload),
    SEND("send", R.string.signal_send),
    PARTIAL("partial", R.string.signal_partial),
    MAYBE_DELIVERED("maybe_delivered", R.string.signal_uncertain),
    REMOTE_LOGOUT_FAILED("remote_logout_failed", R.string.signal_local_only),
    LINK_EXPIRED("link_expired", R.string.signal_expired),
    LINK_CANCELED("link_canceled", R.string.signal_canceled),
    LINK_NETWORK("link_network", R.string.signal_network),
    LINK_REJECTED("link_rejected", R.string.signal_rejected),
    LINK_OUTDATED("link_outdated", R.string.signal_outdated),
    LINK_UNKNOWN("link_unknown", R.string.signal_unknown),
    UNKNOWN("", R.string.signal_unknown),
}

internal fun signalError(token: String): SignalError =
    SignalError.entries.firstOrNull { it.token == token } ?: SignalError.UNKNOWN

class SignalException(
    val kind: SignalError,
) : Exception("Signal operation failed")

class GoSignalMessenger(
    private val account: SignalAccount,
    private val text: (Int) -> String,
) : Messenger {
    override val network = Network.SIGNAL

    override suspend fun isLinked(): Boolean = account.linked()

    override suspend fun listGroups(): List<ChatTarget> = parseGroups(account.groupsJSON(), network)

    override suspend fun sendPhoto(
        target: ChatTarget,
        jpeg: File,
        caption: String,
    ): SendOutcome =
        try {
            account.sendPhoto(target.id, jpeg.absolutePath, caption)
            SendOutcome.Sent
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (failure: SignalException) {
            val kind = failure.kind
            val uncertain = kind in setOf(SignalError.NETWORK, SignalError.TIMEOUT, SignalError.UNKNOWN)
            SendOutcome.Failed(
                text(if (uncertain) R.string.signal_uncertain else kind.messageRes),
                uncertain = uncertain || kind == SignalError.MAYBE_DELIVERED || kind == SignalError.PARTIAL,
            )
        } catch (_: Exception) {
            SendOutcome.Failed(text(R.string.signal_uncertain), uncertain = true)
        }
}
