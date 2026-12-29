package org.aufner.multiposter.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import org.aufner.multiposter.R
import org.aufner.multiposter.domain.AfterSend

@Composable
internal fun StopSendingDialog(
    onDismiss: () -> Unit,
    onStop: () -> Unit,
) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.send_stop_title)) },
        text = { Text(stringResource(R.string.send_stop_message)) },
        confirmButton = {
            TextButton(
                onClick = {
                    onDismiss()
                    onStop()
                },
            ) {
                Text(stringResource(R.string.send_stop))
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) { Text(stringResource(R.string.send_continue)) }
        },
    )
}

/** Sending again may post twice where the answer was unclear, so the user decides with the names in view. */
@Composable
internal fun UnclearRetryDialog(
    rows: List<TargetUiState>,
    onDismiss: () -> Unit,
    onRetry: (Set<String>) -> Unit,
) {
    val (unclear, certain) = rows.partition { it.uncertain }
    val answer: (List<TargetUiState>) -> Unit = { chosen ->
        onDismiss()
        onRetry(chosen.mapTo(mutableSetOf()) { it.target.key })
    }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.unclear_title)) },
        text = {
            Text(
                stringResource(R.string.unclear_message, unclear.joinToString { it.target.title }),
                Modifier.verticalScroll(rememberScrollState()),
            )
        },
        confirmButton = {
            Column {
                if (certain.isNotEmpty()) {
                    TextButton(onClick = { answer(certain) }) {
                        Text(pluralStringResource(R.plurals.unclear_only_certain, certain.size, certain.size))
                    }
                }
                TextButton(onClick = { answer(rows) }) {
                    Text(stringResource(if (certain.isEmpty()) R.string.unclear_anyway else R.string.unclear_all))
                }
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) { Text(stringResource(R.string.cancel_action)) }
        },
    )
}

/** One tap decides; closing the sheet keeps the photo. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun AfterSendSheet(onChoose: (AfterSend) -> Unit) {
    ModalBottomSheet(onDismissRequest = { onChoose(AfterSend.KEEP) }) {
        Column(
            Modifier.fillMaxWidth().padding(horizontal = 24.dp).padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(stringResource(R.string.after_send_title), style = MaterialTheme.typography.titleLarge)
            val size = Modifier.fillMaxWidth().heightIn(min = 52.dp)
            Button(onClick = { onChoose(AfterSend.KEEP) }, modifier = size) {
                Text(stringResource(R.string.after_send_keep))
            }
            OutlinedButton(onClick = { onChoose(AfterSend.MOVE) }, modifier = size) {
                Text(stringResource(R.string.after_send_move))
            }
            OutlinedButton(onClick = { onChoose(AfterSend.DELETE) }, modifier = size) {
                Text(stringResource(R.string.after_send_delete))
            }
        }
    }
}
