package org.aufner.multiposter.ui

import android.content.res.Resources
import android.net.Uri
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.ViewModel
import org.aufner.multiposter.R
import org.aufner.multiposter.domain.Photo

/** Where the user is; it outlives a rotation, so an open post stays open. */
class NavigationViewModel : ViewModel() {
    var screen by mutableStateOf<Screen>(Screen.Gallery)

    /** Where Back leads from the settings. */
    var returnTo: Screen = Screen.Gallery
        private set

    /** The start intent was handled; a rotation must not open the shared photo again. */
    var started = false

    /** Changes to a post that was not sent; the next photo starts with them. */
    var draft: ComposeDraft? = null

    /** A post is on its way or has unanswered failures; a photo shared now opens afterwards. */
    var isRunning = false
    var waitingPhoto: Uri? = null
    private var sessions = 0L

    fun openSettings(from: Screen) {
        returnTo = from
        screen = Screen.Settings
    }

    fun openPhoto(
        uri: Uri,
        photo: Photo?,
    ) {
        screen = Screen.Compose(uri, photo, ++sessions)
    }
}

/** One line for the gallery after a post. */
internal fun Resources.resultMessage(result: SendResult): String {
    val posts =
        when {
            result.sent == 0 -> getString(R.string.result_nothing_sent, result.failed)
            result.failed == 0 -> getQuantityString(R.plurals.result_sent, result.sent, result.sent)
            else -> getString(R.string.result_partly, result.sent, result.sent + result.failed)
        }
    val photo =
        when (result.photo) {
            PhotoResult.DELETED -> R.string.photo_deleted
            PhotoResult.MOVED -> R.string.photo_moved
            PhotoResult.MOVE_FAILED -> R.string.move_failed
            PhotoResult.KEPT, null -> return posts
        }
    return "$posts ${getString(photo)}"
}
