package org.aufner.multiposter.ui

import androidx.compose.runtime.Composable
import androidx.compose.ui.res.stringResource
import org.aufner.multiposter.R
import org.aufner.multiposter.domain.AfterSend
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.TargetKind

@Composable
internal fun networkLabel(network: Network): String =
    when (network) {
        Network.TELEGRAM -> stringResource(R.string.network_telegram)
        Network.BLUESKY -> stringResource(R.string.network_bluesky)
        Network.MASTODON -> stringResource(R.string.network_mastodon)
        Network.DISCORD -> stringResource(R.string.network_discord)
        Network.WORDPRESS -> stringResource(R.string.network_wordpress)
        Network.THREADS -> stringResource(R.string.network_threads)
        Network.PINTEREST -> stringResource(R.string.network_pinterest)
        Network.X -> stringResource(R.string.network_x)
        Network.INSTAGRAM -> stringResource(R.string.network_instagram)
        Network.SIGNAL -> stringResource(R.string.network_signal)
        Network.WHATSAPP -> stringResource(R.string.network_whatsapp)
    }

@Composable
internal fun targetKindLabel(kind: TargetKind): String =
    when (kind) {
        TargetKind.GROUP -> stringResource(R.string.section_groups)
        TargetKind.PROFILE -> stringResource(R.string.section_profiles)
        TargetKind.CHAT -> stringResource(R.string.section_chats)
    }

@Composable
internal fun afterSendLabel(afterSend: AfterSend): String =
    when (afterSend) {
        AfterSend.ASK -> stringResource(R.string.after_send_ask)
        AfterSend.KEEP -> stringResource(R.string.after_send_keep)
        AfterSend.DELETE -> stringResource(R.string.after_send_delete)
        AfterSend.MOVE -> stringResource(R.string.after_send_move)
    }
