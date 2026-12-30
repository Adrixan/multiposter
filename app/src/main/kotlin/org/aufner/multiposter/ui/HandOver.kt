package org.aufner.multiposter.ui

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.aufner.multiposter.domain.Network
import java.io.File
import java.io.IOException
import java.util.UUID

private const val KEEP_MILLIS = 60 * 60 * 1000L

private val serviceApps =
    mapOf(
        Network.INSTAGRAM to "com.instagram.android",
        Network.THREADS to "com.instagram.barcelona",
        Network.PINTEREST to "com.pinterest",
        Network.X to "com.twitter.android",
    )

/** Only a post that is surely not online: finishing an unclear one by hand could publish it twice. */
internal val TargetUiState.canHandOver: Boolean
    get() = status == TargetStatus.FAILED && !uncertain && target.network in serviceApps

/** Opens the service's own app with photo and text. The user publishes there; nothing is sent from here. */
internal suspend fun Context.handOver(
    network: Network,
    photo: File,
    caption: String,
): Boolean {
    val copy = withContext(Dispatchers.IO) { sharedCopy(cacheDir, photo) } ?: return false
    // Instagram ignores a shared text.
    if (caption.isNotBlank()) {
        getSystemService(ClipboardManager::class.java)?.setPrimaryClip(ClipData.newPlainText(null, caption))
    }
    return shareFile(copy, "image/jpeg", caption, serviceApps[network])
}

/** The other app may read the photo after this run has ended, so it gets a copy that stays for an hour or longer. */
internal fun sharedCopy(
    cache: File,
    photo: File,
    now: Long = System.currentTimeMillis(),
): File? =
    try {
        val directory = File(cache, "shared")
        directory.listFiles()?.filter { now - it.lastModified() > KEEP_MILLIS }?.forEach { it.delete() }
        photo.copyTo(File(directory, "${UUID.randomUUID()}.jpg"))
    } catch (_: IOException) {
        null
    }
