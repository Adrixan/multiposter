package org.aufner.multiposter.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.material3.Button
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import org.aufner.multiposter.R
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.photoNetworks

private val publicNetworks = photoNetworks + setOf(Network.BLUESKY, Network.MASTODON, Network.WORDPRESS)
private const val NAMED_RECIPIENTS = 2

/**
 * Stays on screen below the scrolling list: who gets the post, what stands in the way, and the one button that matters
 * now (send, stop, or send again).
 */
@Composable
internal fun SendBar(
    state: ComposeUiState,
    actions: SendBarActions,
) {
    Surface(shadowElevation = 8.dp) {
        Column(
            modifier =
                Modifier
                    .windowInsetsPadding(
                        WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom),
                    ).fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            when {
                state.isSending -> RunProgress(state, actions.onStop)
                state.isLocked -> RunResult(state, actions)
                else -> ReadyToSend(state, actions)
            }
        }
    }
}

internal class SendBarActions(
    val onSend: (withoutMissing: Boolean) -> Unit,
    val onStop: () -> Unit,
    val onRetry: (Set<String>) -> Unit,
    val onDone: () -> Unit,
)

@Composable
private fun ReadyToSend(
    state: ComposeUiState,
    actions: SendBarActions,
) {
    val rows = state.selectedRows
    val block = sendBlock(state)
    if (rows.size > 1) RecipientSummary(rows)
    PublicNotice(rows)
    if (state.prepareFailed) BarNote(stringResource(R.string.prepare_failed), warning = true)
    if (block == SendBlock.CAPTION_TOO_LONG) CaptionWarnings(state)
    if (block == SendBlock.NETWORK_MISSING) MissingNetworks(state) { actions.onSend(true) }
    if (block == SendBlock.NO_TARGET) BarNote(stringResource(R.string.send_block_target))
    if (block == SendBlock.NO_CAPTION) BarNote(stringResource(R.string.send_block_caption))
    Button(
        onClick = { actions.onSend(false) },
        enabled = block == null,
        modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp),
    ) {
        Text(
            when (rows.size) {
                0 -> stringResource(R.string.send_action)
                1 -> stringResource(R.string.send_to_one, rows.single().target.title)
                else -> pluralStringResource(R.plurals.send_to_many, rows.size, rows.size)
            },
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun RecipientSummary(rows: List<TargetUiState>) {
    // Never "und 1 weiteres" where the name itself fits.
    val shown = if (rows.size == NAMED_RECIPIENTS + 1) rows.size else NAMED_RECIPIENTS
    val names = rows.take(shown).joinToString { it.target.title }
    val more = rows.size - shown
    Text(
        if (more > 0) pluralStringResource(R.plurals.recipients_more, more, names, more) else names,
        style = MaterialTheme.typography.bodyMedium,
        maxLines = 2,
        overflow = TextOverflow.Ellipsis,
    )
}

@Composable
private fun PublicNotice(rows: List<TargetUiState>) {
    val names =
        rows
            .filter { it.target.network in publicNetworks }
            .map { row ->
                val name = networkLabel(row.target.network)
                if ("-fb-" in row.target.id) stringResource(R.string.with_facebook, name) else name
            }.distinct()
    if (names.isNotEmpty()) BarNote(stringResource(R.string.photo_public, names.joinToString()))
}

/** Preselected recipients on a network that still loads or does not answer: wait, or send without them. */
@Composable
private fun MissingNetworks(
    state: ComposeUiState,
    onSendWithout: () -> Unit,
) {
    val missing = state.missingRecipients()
    missing.forEach { (messenger, count) ->
        val name = networkLabel(messenger.network)
        if (messenger.isLoading) {
            BarNote(stringResource(R.string.network_groups_loading, name))
        } else {
            BarNote(pluralStringResource(R.plurals.send_block_network, count, name, count), warning = true)
        }
    }
    if (canStartSending(state.withoutMissing())) {
        val names = missing.keys.map { networkLabel(it.network) }.joinToString()
        TextButton(
            onClick = onSendWithout,
            contentPadding = PaddingValues(),
            modifier = Modifier.heightIn(min = 48.dp),
        ) {
            Text(stringResource(R.string.send_without, names))
        }
    }
}

@Composable
private fun RunProgress(
    state: ComposeUiState,
    onStop: () -> Unit,
) {
    val total = state.selectedRows.size
    val left = state.selectedRows.count { it.status == TargetStatus.WAITING || it.status == TargetStatus.SENDING }
    val done = total - left
    Text(
        stringResource(if (state.isStopping) R.string.send_stopping else R.string.send_progress, done, total),
        style = MaterialTheme.typography.titleSmall,
        modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
    )
    LinearProgressIndicator(progress = { done.toFloat() / total.coerceAtLeast(1) }, modifier = Modifier.fillMaxWidth())
    OutlinedButton(
        onClick = onStop,
        enabled = !state.isStopping,
        modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp),
    ) {
        Text(stringResource(R.string.send_stop))
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun RunResult(
    state: ComposeUiState,
    actions: SendBarActions,
) {
    val failed = failedTargets(state)
    if (failed.isEmpty()) return
    val sent = state.selectedRows.count { it.status == TargetStatus.SENT }
    Text(
        stringResource(R.string.send_result, sent, state.selectedRows.size),
        style = MaterialTheme.typography.titleSmall,
        modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
    )
    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Button(
            onClick = { actions.onRetry(failed.mapTo(mutableSetOf()) { it.target.key }) },
            modifier = Modifier.heightIn(min = 52.dp),
        ) {
            Text(pluralStringResource(R.plurals.send_retry_count, failed.size, failed.size))
        }
        TextButton(onClick = actions.onDone, modifier = Modifier.heightIn(min = 52.dp)) {
            Text(stringResource(R.string.done_action))
        }
    }
}

/** Recipients whose post failed in the finished run; empty while a run or a retry is still going. */
internal fun failedTargets(state: ComposeUiState): List<TargetUiState> =
    if (state.isSending) emptyList() else state.selectedRows.filter { it.status == TargetStatus.FAILED }

@Composable
private fun CaptionWarnings(state: ComposeUiState) {
    state.captionErrors().forEach { error ->
        val res = if (error.bytes) R.plurals.caption_bytes else R.plurals.caption_characters
        val text = pluralStringResource(res, error.limit, networkLabel(error.network), error.count, error.limit)
        BarNote(text, warning = true)
    }
}

@Composable
private fun BarNote(
    text: String,
    warning: Boolean = false,
) {
    val color = if (warning) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurface
    Text(text, color = color, style = MaterialTheme.typography.bodySmall)
}
