package org.aufner.multiposter.messenger

import org.aufner.multiposter.gocore.bridge.Bridge
import org.aufner.multiposter.gocore.bridge.MyOrg
import org.aufner.multiposter.gocore.bridge.Telegram
import org.aufner.multiposter.gocore.bridge.TelegramApp
import org.aufner.multiposter.gocore.bridge.WhatsApp

enum class MessengerError {
    NOT_AUTHORIZED,
    NOT_LINKED,
    TIMEOUT,

    /** Sending failed before anything was posted. */
    NOT_SENT,
    BAD_PHONE,
    CODE_INVALID,
    PASSWORD_INVALID,
    TOO_MANY_TRIES,
    APP_REJECTED,
    MYORG_NETWORK,
    MYORG_SIGNED_OUT,
    MYORG_UNAVAILABLE,
    REMOTE_LOGOUT_FAILED,
    WHATSAPP_NETWORK,
    WHATSAPP_CODE_REFUSED,
    WHATSAPP_CODE_EXPIRED,
    WHATSAPP_DISCONNECTED,
    WHATSAPP_EXCHANGE,
    WHATSAPP_LOGIN,
    WHATSAPP_PASSKEY,
    WHATSAPP_OUTDATED,
    WHATSAPP_BLOCKED,
    WHATSAPP_REJECTED,

    /** Another number is linked here; it has to be unlinked first. */
    WHATSAPP_OTHER_ACCOUNT,
    WHATSAPP_STORE,

    /** Not a failure: an earlier attempt already linked this app. */
    WHATSAPP_ALREADY_LINKED,

    /** Not a failure: WhatsApp wants a new code on the same connection. */
    WHATSAPP_REFRESH,
    OTHER,
}

/** Reasons of a failed linking (gocore `whatsapp.Reason...`). */
private val whatsAppLinkErrors =
    mapOf(
        "network" to MessengerError.WHATSAPP_NETWORK,
        "code_refused" to MessengerError.WHATSAPP_CODE_REFUSED,
        "code_expired" to MessengerError.WHATSAPP_CODE_EXPIRED,
        "disconnected" to MessengerError.WHATSAPP_DISCONNECTED,
        "exchange" to MessengerError.WHATSAPP_EXCHANGE,
        "login" to MessengerError.WHATSAPP_LOGIN,
        "passkey" to MessengerError.WHATSAPP_PASSKEY,
        "outdated" to MessengerError.WHATSAPP_OUTDATED,
        "temp_ban" to MessengerError.WHATSAPP_BLOCKED,
        "rejected" to MessengerError.WHATSAPP_REJECTED,
        "other_account" to MessengerError.WHATSAPP_OTHER_ACCOUNT,
        "store" to MessengerError.WHATSAPP_STORE,
        "already_linked" to MessengerError.WHATSAPP_ALREADY_LINKED,
        "refresh" to MessengerError.WHATSAPP_REFRESH,
    )

class MessengerException(
    val kind: MessengerError,
    cause: Throwable? = null,
    val diagnosis: String? = null,
) : Exception("Messenger operation failed", cause)

interface TelegramClient {
    fun requestCode(phone: String)

    fun signIn(code: String): Boolean

    fun checkPassword(password: String)

    fun authorized(): Boolean

    fun groupsJSON(): String

    fun sendPhoto(
        groupId: String,
        jpegPath: String,
        caption: String,
    )

    fun logOut()

    fun close()
}

interface WhatsAppClient {
    fun linked(): Boolean

    fun pairCode(phone: String): String

    fun refreshPairCode(): String

    fun waitPaired()

    fun groupsJSON(): String

    fun sendPhoto(
        groupId: String,
        jpegPath: String,
        caption: String,
    )

    fun logOut()

    fun close()
}

interface MyOrgClient {
    fun requestCode(phone: String)

    fun login(code: String)

    fun fetchApp(): TelegramCredentials

    fun diagnosis(): String

    fun close()
}

data class TelegramCredentials(
    val apiId: Long,
    val apiHash: String,
)

class GoTelegramClientFactory : (Long, String, String) -> TelegramClient {
    override fun invoke(
        apiId: Long,
        apiHash: String,
        sessionPath: String,
    ): TelegramClient = GoTelegram(Bridge.newTelegram(apiId, apiHash, sessionPath))
}

class GoWhatsAppClientFactory : (String, String) -> WhatsAppClient {
    override fun invoke(
        dbPath: String,
        deviceName: String,
    ): WhatsAppClient = GoWhatsApp(Bridge.newWhatsApp(dbPath, deviceName))
}

class GoMyOrgClientFactory : () -> MyOrgClient {
    override fun invoke(): MyOrgClient = GoMyOrg(Bridge.newMyOrg())
}

private class GoTelegram(
    private val telegram: Telegram,
) : TelegramClient {
    override fun requestCode(phone: String) = call { telegram.requestCode(phone) }

    override fun signIn(code: String): Boolean = call { telegram.signIn(code) }

    override fun checkPassword(password: String) = call { telegram.checkPassword(password) }

    override fun authorized(): Boolean = call { telegram.authorized() }

    override fun groupsJSON(): String = call { telegram.groupsJSON() }

    override fun sendPhoto(
        groupId: String,
        jpegPath: String,
        caption: String,
    ) = call { telegram.sendPhoto(groupId, jpegPath, caption) }

    override fun logOut() = call { telegram.logOut() }

    override fun close() = telegram.close()

    private inline fun <T> call(block: () -> T): T = bridgeCall(block, classify = ::classify)

    private fun classify(message: String): MessengerError =
        when {
            Bridge.isNotAuthorized(message) -> MessengerError.NOT_AUTHORIZED
            Bridge.isTelegramBadPhone(message) -> MessengerError.BAD_PHONE
            Bridge.isTelegramCodeInvalid(message) -> MessengerError.CODE_INVALID
            Bridge.isTelegramPasswordInvalid(message) -> MessengerError.PASSWORD_INVALID
            Bridge.isTelegramTooManyTries(message) -> MessengerError.TOO_MANY_TRIES
            Bridge.isTelegramAppRejected(message) -> MessengerError.APP_REJECTED
            Bridge.isNotSent(message) -> MessengerError.NOT_SENT
            message.contains("no answer within", ignoreCase = true) -> MessengerError.TIMEOUT
            else -> MessengerError.OTHER
        }
}

private class GoWhatsApp(
    private val whatsapp: WhatsApp,
) : WhatsAppClient {
    override fun linked(): Boolean = call { whatsapp.linked() }

    override fun pairCode(phone: String): String = pairingCall { whatsapp.pairCode(phone) }

    override fun refreshPairCode(): String = pairingCall { whatsapp.refreshPairCode() }

    override fun waitPaired() = pairingCall { whatsapp.waitPaired() }

    override fun groupsJSON(): String = call { whatsapp.groupsJSON() }

    override fun sendPhoto(
        groupId: String,
        jpegPath: String,
        caption: String,
    ) = call { whatsapp.sendPhoto(groupId, jpegPath, caption) }

    override fun logOut() = call { whatsapp.logOut() }

    override fun close() = whatsapp.close()

    private inline fun <T> call(block: () -> T): T = bridgeCall(block, classify = ::classify)

    private inline fun <T> pairingCall(block: () -> T): T =
        bridgeCall(
            block = block,
            classify = { message -> whatsAppLinkErrors[Bridge.whatsAppLinkFailure(message)] ?: classify(message) },
            diagnose = { runCatching { whatsapp.diagnosis() }.getOrNull()?.takeIf { it.isNotBlank() } },
        )

    private fun classify(message: String): MessengerError =
        when {
            Bridge.isNotLinked(message) -> MessengerError.NOT_LINKED
            Bridge.isRemoteLogoutFailed(message) -> MessengerError.REMOTE_LOGOUT_FAILED
            Bridge.isNotSent(message) -> MessengerError.NOT_SENT
            message.contains("no answer within", ignoreCase = true) -> MessengerError.TIMEOUT
            else -> MessengerError.OTHER
        }
}

private class GoMyOrg(
    private val myOrg: MyOrg,
) : MyOrgClient {
    override fun requestCode(phone: String) = call { myOrg.requestCode(phone) }

    override fun login(code: String) = call { myOrg.login(code) }

    override fun fetchApp(): TelegramCredentials =
        call {
            val app: TelegramApp = myOrg.fetchApp()
            TelegramCredentials(app.getAPIID(), app.getAPIHash())
        }

    override fun diagnosis(): String = myOrg.diagnosis()

    override fun close() = myOrg.close()

    private inline fun <T> call(block: () -> T): T =
        bridgeCall(
            block = block,
            classify = ::classify,
            diagnose = { kind ->
                if (kind == MessengerError.MYORG_UNAVAILABLE) {
                    runCatching { myOrg.diagnosis() }.getOrNull()?.takeIf { it.isNotBlank() }
                } else {
                    null
                }
            },
        )

    private fun classify(message: String): MessengerError =
        when {
            Bridge.isMyOrgBadPhone(message) -> MessengerError.BAD_PHONE
            Bridge.isMyOrgCodeInvalid(message) -> MessengerError.CODE_INVALID
            Bridge.isMyOrgTooManyTries(message) -> MessengerError.TOO_MANY_TRIES
            Bridge.isMyOrgNetwork(message) -> MessengerError.MYORG_NETWORK
            Bridge.isMyOrgSignedOut(message) -> MessengerError.MYORG_SIGNED_OUT
            Bridge.isMyOrgUnavailable(message) -> MessengerError.MYORG_UNAVAILABLE
            message.contains("no answer within", ignoreCase = true) -> MessengerError.TIMEOUT
            else -> MessengerError.OTHER
        }
}

private inline fun <T> bridgeCall(
    block: () -> T,
    diagnose: (MessengerError) -> String? = { null },
    classify: (String) -> MessengerError,
): T =
    runCatching(block).getOrElse { failure ->
        if (failure is kotlinx.coroutines.CancellationException || failure !is Exception) throw failure
        val kind = classify(failure.message.orEmpty())
        throw MessengerException(kind, failure, diagnose(kind))
    }
