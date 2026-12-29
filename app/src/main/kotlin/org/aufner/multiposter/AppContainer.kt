package org.aufner.multiposter

import android.content.Context
import org.aufner.multiposter.data.MediaStorePhotoRepository
import org.aufner.multiposter.domain.Messenger
import org.aufner.multiposter.domain.PhotoRepository
import org.aufner.multiposter.messenger.GoMyOrgClientFactory
import org.aufner.multiposter.messenger.GoSignalMessenger
import org.aufner.multiposter.messenger.GoSocialMessenger
import org.aufner.multiposter.messenger.GoTelegramClientFactory
import org.aufner.multiposter.messenger.GoTelegramMessenger
import org.aufner.multiposter.messenger.GoWhatsAppClientFactory
import org.aufner.multiposter.messenger.GoWhatsAppMessenger
import org.aufner.multiposter.messenger.PairingKeepAlive
import org.aufner.multiposter.messenger.PairingServiceKeepAlive
import org.aufner.multiposter.messenger.SendFailureReasons
import org.aufner.multiposter.messenger.SignalAccount
import org.aufner.multiposter.messenger.SocialAccounts
import org.aufner.multiposter.messenger.TelegramAccount
import org.aufner.multiposter.messenger.TelegramCredentials
import org.aufner.multiposter.messenger.WhatsAppAccount
import org.aufner.multiposter.messenger.signalClientFactory
import org.aufner.multiposter.messenger.socialAccounts

/**
 * Hand-written DI: creates the app's long-lived objects once. UI code only reads [photoRepository] and
 * [messengers].
 */
class AppContainer(
    val context: Context,
    val photoRepository: PhotoRepository = MediaStorePhotoRepository(context),
    val telegramAccount: TelegramAccount =
        TelegramAccount(
            directory = java.io.File(context.noBackupFilesDir, "telegram"),
            clientFactory = GoTelegramClientFactory(),
            myOrgFactory = GoMyOrgClientFactory(),
            builtInApp = builtInTelegramApp(),
        ),
    val whatsappAccount: WhatsAppAccount =
        WhatsAppAccount(
            directory = java.io.File(context.noBackupFilesDir, "whatsapp"),
            clientFactory = GoWhatsAppClientFactory(),
        ),
    val social: SocialAccounts = socialAccounts(context.noBackupFilesDir),
    val signalAccount: SignalAccount =
        SignalAccount(java.io.File(context.noBackupFilesDir, "signal"), signalClientFactory),
) {
    val pairingKeepAlive: PairingKeepAlive = PairingServiceKeepAlive(context)
    val messengers: List<Messenger> =
        listOf(
            GoSocialMessenger(social.bluesky, context::getString),
            GoSocialMessenger(social.mastodon, context::getString),
            GoSocialMessenger(social.discord, context::getString),
            GoSocialMessenger(social.wordpress, context::getString),
            GoSignalMessenger(signalAccount, context::getString),
            GoTelegramMessenger(
                telegramAccount,
                SendFailureReasons(
                    context.getString(R.string.send_not_linked),
                    context.getString(R.string.send_not_sent),
                    context.getString(R.string.send_unclear),
                ),
            ),
            GoWhatsAppMessenger(
                whatsappAccount,
                SendFailureReasons(
                    context.getString(R.string.send_not_linked),
                    context.getString(R.string.send_not_sent),
                    context.getString(R.string.send_unclear),
                ),
            ),
        ) + social.photos.values.map { GoSocialMessenger(it, context::getString) }
}

private fun builtInTelegramApp(): TelegramCredentials? =
    if (BuildConfig.TELEGRAM_API_ID > 0L && BuildConfig.TELEGRAM_API_HASH.isNotEmpty()) {
        TelegramCredentials(BuildConfig.TELEGRAM_API_ID, BuildConfig.TELEGRAM_API_HASH)
    } else {
        null
    }
