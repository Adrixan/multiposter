package org.aufner.multiposter.ui

import android.net.Uri
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.Photo

sealed interface Screen {
    data object Gallery : Screen

    data object Settings : Screen

    data class Link(
        val network: Network,
    ) : Screen

    data class Compose(
        val uri: Uri,
        val photo: Photo?,
        val sessionId: Long,
    ) : Screen
}
