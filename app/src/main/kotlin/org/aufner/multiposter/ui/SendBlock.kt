package org.aufner.multiposter.ui

/** Why the send button is off, most helpful reason first. */
internal enum class SendBlock { LOCKED, NETWORK_MISSING, NO_TARGET, NO_CAPTION, CAPTION_TOO_LONG }

internal fun sendBlock(state: ComposeUiState): SendBlock? =
    when {
        state.isLoading || state.isComplete || state.isLocked -> SendBlock.LOCKED
        state.missingRecipients().isNotEmpty() -> SendBlock.NETWORK_MISSING
        state.selectedRows.isEmpty() -> SendBlock.NO_TARGET
        state.caption.isBlank() -> SendBlock.NO_CAPTION
        state.captionErrors().isNotEmpty() -> SendBlock.CAPTION_TOO_LONG
        else -> null
    }

internal fun canStartSending(state: ComposeUiState): Boolean = sendBlock(state) == null

/** Ticked or expected recipients per network that is still loading or did not answer. */
internal fun ComposeUiState.missingRecipients(): Map<MessengerUiState, Int> {
    val expected = selectedKeys + pendingKeys
    return messengers
        .filter { it.isLoading || it.hasError }
        .associateWith { messenger -> expected.count { it.startsWith("${messenger.network.name}:") } }
        .filterValues { it > 0 }
}

/** The post without the recipients of networks that do not answer. */
internal fun ComposeUiState.withoutMissing(): ComposeUiState {
    val missing = missingRecipients().keys.map { it.network }
    return copy(
        pendingKeys = emptySet(),
        targets = targets.map { if (it.target.network in missing) it.copy(selected = false) else it },
    )
}
