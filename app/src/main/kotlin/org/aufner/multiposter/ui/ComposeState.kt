package org.aufner.multiposter.ui

import android.net.Uri
import org.aufner.multiposter.domain.ChatTarget
import org.aufner.multiposter.domain.InstagramCheck
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.Photo
import org.aufner.multiposter.settings.RecipientList
import org.aufner.multiposter.settings.Settings
import java.text.Collator
import java.util.Locale

enum class TargetStatus { WAITING, SENDING, SENT, FAILED }

enum class PhotoAction { DELETE, MOVE }

enum class PhotoResult { KEPT, DELETED, MOVED, MOVE_FAILED }

/**
 * One recipient. [pinned] rows sit in "Deine Auswahl"; a single tick never changes it, so rows do not jump under the
 * finger. [uncertain]: the failed post may have arrived anyway.
 */
data class TargetUiState(
    val target: ChatTarget,
    val selected: Boolean = false,
    val isDefault: Boolean = false,
    val pinned: Boolean = false,
    val status: TargetStatus = TargetStatus.WAITING,
    val failureReason: String? = null,
    val retryable: Boolean = false,
    val uncertain: Boolean = false,
    val instagramCheck: InstagramCheck? = null,
)

data class MessengerUiState(
    val network: Network,
    val isLinked: Boolean? = null,
    val isLoading: Boolean = true,
    val hasError: Boolean = false,
    val errorRes: Int? = null,
    val captionLimit: Int? = null,
)

/** The photo to post, with unsent changes carried over from the photo before it. */
class NewPost(
    val source: Uri,
    val photo: Photo?,
    val draft: ComposeDraft? = null,
)

/**
 * What the user changed in a post that was not sent, so that picking another photo does not lose it. Null parts follow
 * the settings.
 */
data class ComposeDraft(
    val caption: String?,
    val keys: Set<String>?,
)

/** What a finished run did; [photo] is null when nothing was sent. */
data class SendResult(
    val sent: Int,
    val failed: Int,
    val photo: PhotoResult?,
)

data class ComposeUiState(
    val settings: Settings = Settings(),
    val caption: String = Settings().caption,
    val targets: List<TargetUiState> = emptyList(),
    /** Preselected recipients whose network has not answered yet; they are ticked as soon as they load. */
    val pendingKeys: Set<String> = emptySet(),
    val messengers: List<MessengerUiState> = emptyList(),
    val isSending: Boolean = false,
    val isStopping: Boolean = false,
    val prepareFailed: Boolean = false,
    val isLoading: Boolean = true,
    val showAfterSend: Boolean = false,
    /** The photo change that Android's own dialog has to confirm next. */
    val photoRequest: PhotoAction? = null,
    val isComplete: Boolean = false,
    val result: SendResult? = null,
)

internal val ComposeUiState.selectedRows: List<TargetUiState>
    get() = targets.filter { it.selected }

internal val ComposeUiState.selectedKeys: Set<String>
    get() = selectedRows.mapTo(mutableSetOf()) { it.target.key }

internal val ComposeUiState.loadedKeys: Set<String>
    get() = targets.mapTo(mutableSetOf()) { it.target.key }

/** From the first post on, caption and selection belong to the run: retries send the same post to the same targets. */
internal val ComposeUiState.isLocked: Boolean
    get() = isSending || targets.any { it.status == TargetStatus.SENT || it.retryable }

/** "Deine Auswahl" shows exactly the ticked rows again. */
internal fun ComposeUiState.repinned(): ComposeUiState = copy(targets = targets.map { it.copy(pinned = it.selected) })

/** Loaded recipients, plus the expected ones on networks that are still loading or did not answer. */
internal val ComposeUiState.knownKeys: Set<String>
    get() {
        val waiting = messengers.filter { it.isLoading || it.hasError }.map { "${it.network.name}:" }
        val expected = settings.recipientLists.flatMapTo(mutableSetOf()) { it.keys } + pendingKeys
        return loadedKeys + expected.filter { key -> waiting.any { key.startsWith(it) } }
    }

/** One tap on a saved list; members on a network that is still loading follow once it has answered. */
internal fun ComposeUiState.withListToggled(list: RecipientList): ComposeUiState {
    val toggled = toggledListSelection(list, settings.recipientLists, knownKeys, selectedKeys + pendingKeys)
    return copy(
        pendingKeys = toggled - loadedKeys,
        targets = targets.map { it.copy(selected = it.target.key in toggled) },
    ).repinned()
}

internal fun ComposeUiState.withoutSelection(): ComposeUiState =
    copy(pendingKeys = emptySet(), targets = targets.map { it.copy(selected = false, pinned = false) })

internal fun ComposeUiState.withMessenger(
    network: Network,
    transform: (MessengerUiState) -> MessengerUiState,
): ComposeUiState = copy(messengers = messengers.map { if (it.network == network) transform(it) else it })

internal fun ComposeUiState.withTarget(
    key: String,
    transform: (TargetUiState) -> TargetUiState,
): ComposeUiState = copy(targets = targets.map { if (it.target.key == key) transform(it) else it })

/** Replaces the rows of [network]; known rows keep their tick, new ones follow the preselection. */
internal fun ComposeUiState.withLoadedTargets(
    network: Network,
    loaded: List<ChatTarget>,
): ComposeUiState {
    val known = targets.associateBy { it.target.key }
    val rows =
        loaded.map { target ->
            val expected = target.key in pendingKeys
            val row = known[target.key] ?: TargetUiState(target)
            row.copy(
                target = target,
                selected = row.selected || expected,
                pinned = row.pinned || expected,
                isDefault = target.key in settings.defaultKeys,
            )
        }
    return copy(
        pendingKeys = pendingKeys.filterNotTo(mutableSetOf()) { it.startsWith("${network.name}:") },
        targets = (targets.filterNot { it.target.network == network } + rows).sortedWith(targetComparator),
    )
}

/** The user's changes while nothing of the post was sent; null when there are none. */
internal fun ComposeUiState.unsentDraft(): ComposeDraft? {
    if (isLoading || isSending || targets.any { it.status == TargetStatus.SENT }) return null
    val keys = selectedKeys + pendingKeys
    return ComposeDraft(
        caption = caption.takeIf { it != settings.caption },
        keys = keys.takeIf { it != preselectedKeys(settings) },
    ).takeIf { it.caption != null || it.keys != null }
}

/** Defaults win over the last selection. */
internal fun preselectedKeys(settings: Settings): Set<String> = settings.defaultKeys.ifEmpty { settings.selectedKeys }

private val targetComparator =
    compareBy<TargetUiState, String>(Collator.getInstance(Locale.GERMAN)::compare) { it.target.title }
        .thenBy { it.target.network.name }
        .thenBy { it.target.id }
