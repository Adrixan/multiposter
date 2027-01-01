package org.aufner.multiposter.messenger

import androidx.annotation.StringRes
import kotlinx.coroutines.CancellationException
import org.aufner.multiposter.R
import org.aufner.multiposter.domain.ChatTarget
import org.aufner.multiposter.domain.InstagramCheck
import org.aufner.multiposter.domain.Messenger
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.SendOutcome
import org.aufner.multiposter.domain.photoNetworks
import java.io.File

enum class SocialError(
    @param:StringRes val messageRes: Int,
) {
    CHALLENGE(R.string.photo_challenge),
    UPLOAD_FAILED(R.string.photo_upload_failed),
    NO_DESTINATION(R.string.photo_no_board),
    DESTINATION_CONFLICT(R.string.photo_conflict),
    BAD_INPUT(R.string.social_input),
    BAD_LOGIN(R.string.social_login),
    TWO_FACTOR(R.string.social_factor),
    SIGNED_OUT(R.string.social_signed_out),
    CODE_INVALID(R.string.social_code_invalid),
    SERVER_UNSUPPORTED(R.string.social_server),
    WEBHOOK_GONE(R.string.social_gone),
    CAPTION_TOO_LONG(R.string.social_too_long),
    IMAGE_REJECTED(R.string.social_image),
    RATE_LIMITED(R.string.social_rate),
    NETWORK(R.string.social_network),
    TIMEOUT(R.string.social_timeout),
    REJECTED(R.string.social_rejected),
    STORE(R.string.social_store),
    REMOTE_LOGOUT_FAILED(R.string.social_local_only),
    NO_BROWSER(R.string.social_no_browser),
    UNKNOWN(R.string.social_unknown),
}

internal fun socialError(token: String): SocialError =
    SocialError.entries.firstOrNull { it != SocialError.NO_BROWSER && it.name.lowercase() == token }
        ?: SocialError.UNKNOWN

class SocialException(
    val kind: SocialError,
    /** Step and answer of the service, such as "publish 404"; made of codes only, never of a message. */
    val detail: String = "",
    val instagramCheck: InstagramCheck? = null,
) : Exception("Social operation failed")

class GoSocialMessenger(
    private val account: SocialAccount<*>,
    private val message: (Int) -> String,
) : Messenger {
    override val network = account.network

    override suspend fun isLinked(): Boolean = account.linked()

    override suspend fun listGroups(): List<ChatTarget> = account.targets()

    override suspend fun captionLimit(): Int? = account.captionLimit()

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
        } catch (failure: SocialException) {
            val kind = failure.kind
            val noAnswer = kind == SocialError.NETWORK || kind == SocialError.TIMEOUT
            val check = failure.instagramCheck?.takeIf { network == Network.INSTAGRAM }
            val reason =
                when {
                    check != null && kind == SocialError.CHALLENGE -> R.string.instagram_challenge
                    noAnswer -> R.string.social_uncertain
                    kind == SocialError.REJECTED && network in photoNetworks -> R.string.photo_refused
                    else -> kind.messageRes
                }
            val code = if (failure.detail.isEmpty()) "" else "\n${message(R.string.social_detail)} ${failure.detail}"
            SendOutcome.Failed(
                message(reason) + code,
                instagramCheck = check,
                uncertain = noAnswer || kind == SocialError.UNKNOWN,
            )
        } catch (_: Exception) {
            SendOutcome.Failed(message(R.string.social_uncertain), uncertain = true)
        }
}
