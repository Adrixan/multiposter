package org.aufner.multiposter.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.selection.toggleable
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import org.aufner.multiposter.R

/** Heading of one recipient block; it stays at the top while its rows scroll by. */
@Composable
internal fun SectionHeader(section: PickerSection) {
    val kind = section.kind?.let { targetKindLabel(it) }
    val title =
        when {
            kind == null -> stringResource(R.string.selection_title)
            section.network == null -> kind
            else -> stringResource(R.string.section_network, networkLabel(section.network), kind)
        }
    Text(
        stringResource(R.string.section_header, title, section.rows.size),
        style = MaterialTheme.typography.titleSmall,
        color = MaterialTheme.colorScheme.onBackground,
        modifier =
            Modifier
                .fillMaxWidth()
                .background(MaterialTheme.colorScheme.background)
                .padding(horizontal = 16.dp, vertical = 8.dp)
                .semantics { heading() },
    )
}

/** One recipient before the run: the whole row ticks it, the star makes it a default for every post. */
@Composable
internal fun PickerRow(
    row: TargetUiState,
    showNetwork: Boolean,
    onSelect: (Boolean) -> Unit,
    onToggleDefault: () -> Unit,
) {
    val starLabel =
        stringResource(
            R.string.default_star_description,
            row.target.title,
            stringResource(if (row.isDefault) R.string.default_star_on else R.string.default_star_off),
        )
    Row(Modifier.fillMaxWidth().padding(end = 4.dp), verticalAlignment = Alignment.CenterVertically) {
        Row(
            Modifier
                .weight(1f)
                .heightIn(min = 56.dp)
                .toggleable(row.selected, role = Role.Checkbox, onValueChange = onSelect)
                .padding(start = 16.dp, top = 4.dp, bottom = 4.dp),
            horizontalArrangement = Arrangement.spacedBy(16.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Checkbox(checked = row.selected, onCheckedChange = null)
            TargetTitle(row, showNetwork)
        }
        IconButton(
            onClick = onToggleDefault,
            modifier = Modifier.size(48.dp).semantics { contentDescription = starLabel },
        ) {
            Icon(
                painterResource(if (row.isDefault) R.drawable.ic_star else R.drawable.ic_star_outline),
                contentDescription = null,
                tint = if (row.isDefault) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface,
            )
        }
    }
}

/** One recipient during and after the run, with what happened to its post. */
@Composable
internal fun RunRow(
    row: TargetUiState,
    showNetwork: Boolean,
    isRunning: Boolean,
    actions: FailedPostActions,
) {
    val failed = row.status == TargetStatus.FAILED
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 4.dp)) {
        Row(
            Modifier.fillMaxWidth().heightIn(min = 48.dp).semantics(mergeDescendants = true) {},
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(Modifier.weight(1f)) { TargetTitle(row, showNetwork) }
            when (row.status) {
                TargetStatus.WAITING -> {}

                TargetStatus.SENDING -> {
                    CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
                }

                TargetStatus.SENT -> {
                    SentMark()
                }

                TargetStatus.FAILED -> {}
            }
            if (row.status != TargetStatus.SENT) {
                Text(
                    statusLabel(row),
                    style = MaterialTheme.typography.bodyMedium,
                    color = if (failed) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurface,
                )
            }
        }
        if (row.status == TargetStatus.SENT && "-fb-" in row.target.id) {
            Text(stringResource(R.string.facebook_notice), style = MaterialTheme.typography.bodySmall)
        }
        if (failed) RunFailure(row, isRunning, actions)
    }
}

@Composable
private fun RunFailure(
    row: TargetUiState,
    isRunning: Boolean,
    actions: FailedPostActions,
) {
    val unclear = R.string.send_unclear.takeIf { row.uncertain }
    (row.failureReason ?: unclear?.let { stringResource(it) })?.let {
        Text(it, style = MaterialTheme.typography.bodyMedium)
    }
    if (isRunning) return
    FlowRow(horizontalArrangement = Arrangement.spacedBy(24.dp)) {
        if (row.instagramCheck != null) {
            TextButton(
                onClick = { actions.onVerify(row) },
                contentPadding = PaddingValues(),
                modifier = Modifier.heightIn(min = 48.dp),
            ) {
                Text(stringResource(R.string.instagram_verify))
            }
        }
        if (row.retryable) {
            val label = stringResource(R.string.send_retry_named, row.target.title)
            TextButton(
                onClick = { actions.onRetry(row) },
                contentPadding = PaddingValues(),
                modifier = Modifier.heightIn(min = 48.dp).semantics { contentDescription = label },
            ) {
                Text(stringResource(R.string.send_retry))
            }
        }
        if (row.canHandOver) {
            TextButton(
                onClick = { actions.onHandOver(row) },
                contentPadding = PaddingValues(),
                modifier = Modifier.heightIn(min = 48.dp),
            ) {
                Text(stringResource(R.string.hand_over, networkLabel(row.target.network)))
            }
        }
    }
    if (row.canHandOver) Text(stringResource(R.string.hand_over_hint), style = MaterialTheme.typography.bodySmall)
}

@Composable
private fun TargetTitle(
    row: TargetUiState,
    showNetwork: Boolean,
) {
    Column {
        Text(row.target.title, style = MaterialTheme.typography.bodyLarge)
        if (showNetwork) {
            Text(networkLabel(row.target.network), style = MaterialTheme.typography.bodySmall)
        }
    }
}

@Composable
private fun SentMark() {
    Icon(
        painterResource(R.drawable.ic_check),
        contentDescription = stringResource(R.string.status_sent),
        tint = MaterialTheme.colorScheme.primary,
    )
}

@Composable
private fun statusLabel(row: TargetUiState): String =
    stringResource(
        when (row.status) {
            TargetStatus.WAITING -> R.string.status_waiting
            TargetStatus.SENDING -> R.string.status_sending
            TargetStatus.SENT -> R.string.status_sent
            TargetStatus.FAILED -> if (row.uncertain) R.string.status_unclear else R.string.status_not_sent
        },
    )
