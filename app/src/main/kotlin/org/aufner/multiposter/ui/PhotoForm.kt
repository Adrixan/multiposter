package org.aufner.multiposter.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.toggleable
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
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
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import org.aufner.multiposter.R
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.messenger.SocialError

@Composable
internal fun PhotoForm(
    network: Network,
    model: SocialLinkViewModel,
) {
    LaunchedEffect(model) {
        if (model.sites.isEmpty() && model.error == null) model.loadSites(network)
    }
    val name = networkLabel(network)
    if (model.choices.isNotEmpty()) {
        DestinationChoice(network, model)
        LinkFeedback(
            model,
            SocialError.BAD_LOGIN to R.string.photo_login,
            SocialError.REJECTED to R.string.photo_rejected,
        )
        return
    }
    if (model.sites.isNotEmpty()) {
        Text(stringResource(R.string.linked), style = MaterialTheme.typography.titleMedium)
    }
    model.sites.forEach { target ->
        SavedSite(target, model.busy, R.string.photo_remove) { model.loadSites(network, removeId = target.id) }
    }
    Text(stringResource(R.string.photo_sign_in_help, name))
    when (network) {
        Network.INSTAGRAM -> Text(stringResource(R.string.facebook_help))
        Network.THREADS -> Text(stringResource(R.string.threads_help))
        Network.PINTEREST -> Text(stringResource(R.string.pin_help))
        else -> Unit
    }
    val warning =
        if (network == Network.X) stringResource(R.string.x_warning) else stringResource(R.string.photo_warning, name)
    Text(warning, color = MaterialTheme.colorScheme.error)
    LinkFeedback(
        model,
        SocialError.BAD_LOGIN to R.string.photo_login,
        SocialError.REJECTED to R.string.photo_rejected,
    )
    Button(onClick = { model.begin(network) }, enabled = !model.busy) {
        Text(stringResource(R.string.photo_sign_in, name))
    }
}

/** Boards can be linked together. Instagram alone or with Facebook excludes the other. */
@Composable
private fun DestinationChoice(
    network: Network,
    model: SocialLinkViewModel,
) {
    val several = network == Network.PINTEREST
    var picked by rememberSaveable(model.choices.size) { mutableStateOf(emptySet<String>()) }
    Text(
        stringResource(if (several) R.string.pin_choose else R.string.facebook_choose),
        style = MaterialTheme.typography.titleMedium,
    )
    model.choices.forEach { choice ->
        val on = choice.id in picked
        val row = Modifier.fillMaxWidth().heightIn(min = 48.dp)
        val tap = {
            picked =
                if (!several) {
                    setOf(choice.id)
                } else if (on) {
                    picked - choice.id
                } else {
                    picked + choice.id
                }
        }
        Row(
            if (several) {
                row.toggleable(on, enabled = !model.busy, role = Role.Checkbox) { tap() }
            } else {
                row.selectable(on, enabled = !model.busy, role = Role.RadioButton, onClick = tap)
            },
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            if (several) {
                Checkbox(on, onCheckedChange = null, enabled = !model.busy)
            } else {
                RadioButton(on, onClick = null, enabled = !model.busy)
            }
            Text(choice.title, Modifier.weight(1f))
        }
    }
    Button(onClick = { model.choose(network, picked) }, enabled = !model.busy && picked.isNotEmpty()) {
        Text(stringResource(R.string.link_action))
    }
}
