package org.aufner.multiposter.domain

import android.net.Uri

/** The messengers the app posts to. */
enum class Network {
    TELEGRAM,
    WHATSAPP,
    BLUESKY,
    MASTODON,
    DISCORD,
    SIGNAL,
    WORDPRESS,
    INSTAGRAM,
    THREADS,
    PINTEREST,
    X,
}

val photoNetworks = setOf(Network.INSTAGRAM, Network.THREADS, Network.PINTEREST, Network.X)

/** Whether a target is a group, chat or profile; the picker shows them in separate sections. */
enum class TargetKind { GROUP, CHAT, PROFILE }

/**
 * A group, chat or profile the user can post to. [id] is opaque and owned by the network's client (gocore); the app
 * stores and passes it back unchanged. [key] identifies the target across networks.
 */
data class ChatTarget(
    val network: Network,
    val id: String,
    val title: String,
    val kind: TargetKind = TargetKind.GROUP,
) {
    val key: String get() = "${network.name}:$id"
}

/** In-memory only. A check URL can contain private parameters, so keep it out of generated toString output. */
class InstagramCheck internal constructor(
    internal val page: String,
)

/** Result of one post to one target. [reason] is short, user-facing and never contains secrets or paths. */
sealed interface SendOutcome {
    data object Sent : SendOutcome

    /** [uncertain]: the post may have arrived anyway, so sending again can post twice. */
    data class Failed(
        val reason: String,
        val uncertain: Boolean = false,
        val instagramCheck: InstagramCheck? = null,
    ) : SendOutcome
}

/** A gallery photo as MediaStore knows it. [mediaUri] is a `content://media/...` URI. */
data class Photo(
    val mediaId: Long,
    val mediaUri: Uri,
    val displayName: String,
    val dateTakenMillis: Long,
    val dateModifiedSeconds: Long = 0L,
)

/**
 * A gallery folder (MediaStore bucket). [coverUri] points to its newest photo, [relativePath] is its
 * `RELATIVE_PATH` without trailing slash, and [newestDateMillis] is the timestamp of its newest photo.
 */
data class PhotoFolder(
    val id: Long,
    val name: String,
    val photoCount: Int,
    val coverUri: Uri,
    val relativePath: String = "",
    val newestDateMillis: Long = 0L,
)

/** What happens to the original photo after a run. ASK shows the three choices. */
enum class AfterSend { ASK, KEEP, DELETE, MOVE }
