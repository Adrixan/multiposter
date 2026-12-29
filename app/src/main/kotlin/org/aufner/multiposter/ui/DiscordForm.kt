package org.aufner.multiposter.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import org.aufner.multiposter.R
import org.aufner.multiposter.domain.ChatTarget

@Composable
internal fun DiscordForm(model: SocialLinkViewModel) {
    Text(stringResource(R.string.discord_hint))
    SecretField(model, R.string.discord_url)
    NameField(model, R.string.discord_name)
    Button(onClick = model::add, enabled = !model.busy && model.secret.isNotBlank()) {
        Text(stringResource(R.string.discord_add))
    }
    LinkFeedback(model)
    Text(stringResource(R.string.discord_saved), style = MaterialTheme.typography.titleMedium)
    if (!model.busy && model.error == null && model.hooks.isEmpty()) Text(stringResource(R.string.discord_empty))
    model.hooks.forEach { hook ->
        HorizontalDivider()
        HookActions(hook, model)
    }
}

@Composable
private fun HookActions(
    hook: ChatTarget,
    model: SocialLinkViewModel,
) {
    var rename by remember(hook.id) { mutableStateOf<Boolean?>(null) }
    Column(Modifier.fillMaxWidth()) {
        Text(hook.title, style = MaterialTheme.typography.titleSmall)
        val renameLabel = stringResource(R.string.rename_named, hook.title)
        val removeLabel = stringResource(R.string.remove_named, hook.title)
        TextButton(
            onClick = { rename = true },
            enabled = !model.busy,
            modifier = Modifier.semantics { contentDescription = renameLabel },
        ) {
            Text(stringResource(R.string.recipient_list_rename_action))
        }
        TextButton(
            onClick = { rename = false },
            enabled = !model.busy,
            modifier = Modifier.semantics { contentDescription = removeLabel },
        ) {
            Text(stringResource(R.string.discord_remove))
        }
    }
    rename?.let { editing ->
        var name by remember { mutableStateOf(hook.title) }
        AlertDialog(
            onDismissRequest = { rename = null },
            title = { Text(hook.title) },
            text = {
                if (editing) {
                    OutlinedTextField(
                        value = name,
                        onValueChange = { name = it },
                        singleLine = true,
                        label = { Text(stringResource(R.string.recipient_list_name_label)) },
                    )
                } else {
                    Text(stringResource(R.string.discord_remove_hint))
                }
            },
            confirmButton = {
                TextButton(
                    enabled = !model.busy && (!editing || name.isNotBlank()),
                    onClick = {
                        rename = null
                        model.edit(hook.id, if (editing) name else null)
                    },
                ) {
                    Text(stringResource(if (editing) R.string.save_action else R.string.discord_remove))
                }
            },
            dismissButton = {
                TextButton(onClick = { rename = null }) { Text(stringResource(R.string.cancel_action)) }
            },
        )
    }
}
