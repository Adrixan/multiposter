package org.aufner.multiposter.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import org.aufner.multiposter.R
import org.aufner.multiposter.domain.ChatTarget
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.messenger.SocialError

@Composable
internal fun WordPressForm(model: SocialLinkViewModel) {
    LaunchedEffect(model) {
        if (model.sites.isEmpty() && model.error == null) model.loadSites()
    }
    var manual by rememberSaveable { mutableStateOf(false) }
    Text(stringResource(if (manual) R.string.wordpress_manual_hint else R.string.wordpress_hint))
    OutlinedTextField(
        value = model.address,
        onValueChange = { model.address = it },
        singleLine = true,
        enabled = !model.busy,
        label = { Text(stringResource(R.string.wordpress_url)) },
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
        modifier = Modifier.fillMaxWidth(),
    )
    if (manual) {
        NameField(model, R.string.wordpress_user)
        SecretField(model, R.string.wordpress_password)
    }
    LinkFeedback(
        model,
        SocialError.BAD_LOGIN to R.string.wordpress_login,
        SocialError.SERVER_UNSUPPORTED to R.string.wordpress_unsupported,
    )
    if (manual) {
        Button(
            onClick = model::linkSite,
            enabled =
                !model.busy && model.address.isNotBlank() && model.secret.isNotBlank() && model.name.isNotBlank(),
        ) {
            Text(stringResource(R.string.link_action))
        }
    } else {
        Button(onClick = { model.begin(Network.WORDPRESS) }, enabled = !model.busy && model.address.isNotBlank()) {
            Text(stringResource(R.string.sign_in_action))
        }
    }
    TextButton(onClick = { manual = !manual }, enabled = !model.busy, contentPadding = PaddingValues()) {
        Text(stringResource(if (manual) R.string.wordpress_automatic else R.string.wordpress_manual))
    }
    if (model.sites.isNotEmpty()) {
        Text(stringResource(R.string.wordpress_saved), style = MaterialTheme.typography.titleMedium)
    }
    model.sites.forEach { site ->
        SavedSite(site, model.busy, R.string.wordpress_remove_hint) { model.loadSites(removeId = site.id) }
    }
}

@Composable
internal fun SavedSite(
    site: ChatTarget,
    busy: Boolean,
    hint: Int,
    remove: () -> Unit,
) {
    var confirm by remember(site.id) { mutableStateOf(false) }
    val label = stringResource(R.string.remove_named, site.title)
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Text(site.title, Modifier.weight(1f))
        TextButton(
            onClick = { confirm = true },
            enabled = !busy,
            modifier = Modifier.semantics { contentDescription = label },
        ) {
            Text(stringResource(R.string.unlink_action))
        }
    }
    if (confirm) {
        AlertDialog(
            onDismissRequest = { confirm = false },
            title = { Text(site.title) },
            text = { Text(stringResource(hint)) },
            confirmButton = {
                TextButton(onClick = {
                    confirm = false
                    remove()
                }) { Text(stringResource(R.string.unlink_action)) }
            },
            dismissButton = {
                TextButton(onClick = { confirm = false }) { Text(stringResource(R.string.cancel_action)) }
            },
        )
    }
}
