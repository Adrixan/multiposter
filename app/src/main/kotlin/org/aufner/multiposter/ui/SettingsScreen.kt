package org.aufner.multiposter.ui

import androidx.annotation.StringRes
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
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
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.dp
import androidx.lifecycle.ViewModelProvider.AndroidViewModelFactory
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.lifecycle.viewmodel.initializer
import androidx.lifecycle.viewmodel.viewModelFactory
import org.aufner.multiposter.MultiposterApp
import org.aufner.multiposter.R
import org.aufner.multiposter.domain.AfterSend
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.photoNetworks
import org.aufner.multiposter.settings.Settings
import org.aufner.multiposter.settings.SettingsStoreProvider
import org.aufner.multiposter.settings.normalizeMoveFolder

@Composable
@OptIn(ExperimentalMaterial3Api::class)
fun SettingsScreen(
    onBack: () -> Unit,
    onLink: (Network) -> Unit,
) {
    val context = LocalContext.current
    val viewModel: SettingsViewModel =
        viewModel(
            factory =
                viewModelFactory {
                    initializer {
                        val container = (this[AndroidViewModelFactory.APPLICATION_KEY] as MultiposterApp).container
                        SettingsViewModel(
                            SettingsStoreProvider.get(context),
                            container.messengers,
                            container::resetAccount,
                            container::unlinkAccount,
                        )
                    }
                },
        )
    val state by viewModel.state.collectAsState()
    var showLicenses by rememberSaveable { mutableStateOf(false) }
    var pendingUnlink by remember { mutableStateOf<Network?>(null) }
    var pendingReset by remember { mutableStateOf<Network?>(null) }
    androidx.compose.runtime.LaunchedEffect(Unit) { viewModel.refreshLinkStates() }
    if (showLicenses) {
        LicensesScreen(onBack = { showLicenses = false })
        return
    }
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.settings_title)) },
                navigationIcon = {
                    TextButton(onClick = onBack, modifier = Modifier.height(48.dp)) {
                        Text(stringResource(R.string.back_action))
                    }
                },
            )
        },
    ) { padding ->
        Column(
            Modifier
                .fillMaxSize()
                .padding(padding)
                .verticalScroll(rememberScrollState())
                .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            val (shown, more) = platformGroups(state)
            val showMore = viewModel.showMore
            val account: @Composable (Network) -> Unit = { network ->
                AccountRow(
                    network = network,
                    state = state,
                    onLink = onLink,
                    onUnlink = { pendingUnlink = network },
                    onReset = { pendingReset = network },
                    retry = viewModel::refreshLinkStates,
                )
            }
            Heading(R.string.messengers_title)
            shown.forEach { account(it) }
            val checking = state.linkStates.any { it.value == null && it.key !in state.errors }
            if (checking) {
                Text(stringResource(R.string.settings_link_checking))
            }
            if (more.isNotEmpty() && shown.isNotEmpty()) {
                TextButton(
                    onClick = { viewModel.showMore = !showMore },
                    modifier = Modifier.heightIn(min = 48.dp),
                    contentPadding = PaddingValues(),
                ) {
                    Text(stringResource(if (showMore) R.string.networks_more_hide else R.string.networks_more))
                }
            }
            if (showMore || (shown.isEmpty() && !checking)) more.forEach { account(it) }
            PostDefaults(state.settings, viewModel)
            TextButton(
                onClick = { showLicenses = true },
                modifier = Modifier.heightIn(min = 48.dp),
                contentPadding = PaddingValues(),
            ) {
                Text(stringResource(R.string.licenses_title))
            }
        }
    }
    pendingUnlink?.let { network ->
        ConfirmDialog(
            title = stringResource(R.string.unlink_confirm_title, networkLabel(network)),
            text = R.string.unlink_confirm_message,
            action = R.string.unlink_action,
            onDismiss = { pendingUnlink = null },
            onConfirm = { viewModel.unlink(network) },
        )
    }
    pendingReset?.let { network ->
        ConfirmDialog(
            title = stringResource(R.string.reset_confirm_title, networkLabel(network)),
            text = R.string.reset_confirm_message,
            action = R.string.reset_action,
            onDismiss = { pendingReset = null },
            onConfirm = { viewModel.reset(network) },
        )
    }
}

/** Platforms in use, or with something to report, first; the rest waits behind one tap. */
internal fun platformGroups(state: SettingsUiState): Pair<List<Network>, List<Network>> {
    val answered = state.linkStates.keys.filter { state.linkStates[it] != null || it in state.errors }
    return answered.partition { network ->
        state.linkStates[network] == true ||
            network in state.errors ||
            network in state.unlinking ||
            network in state.unlinkFailed ||
            network in state.localOnlyNetworks
    }
}

@Composable
private fun Heading(
    @StringRes title: Int,
) {
    Text(
        stringResource(title),
        style = MaterialTheme.typography.titleMedium,
        modifier = Modifier.semantics { heading() },
    )
}

@Composable
private fun PostDefaults(
    settings: Settings,
    viewModel: SettingsViewModel,
) {
    // Typing must not wait for the store, or the cursor jumps.
    var caption by rememberSaveable { mutableStateOf<String?>(null) }
    OutlinedTextField(
        value = caption ?: settings.caption,
        onValueChange = {
            caption = it
            viewModel.updateCaption(it)
        },
        label = { Text(stringResource(R.string.default_caption_label)) },
        keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences),
        modifier = Modifier.fillMaxWidth(),
    )
    Heading(R.string.after_send_setting_title)
    Column(Modifier.selectableGroup()) {
        AfterSend.entries.forEach { option ->
            val selected = settings.afterSend == option
            Row(
                Modifier
                    .fillMaxWidth()
                    .heightIn(min = 52.dp)
                    .selectable(selected, role = Role.RadioButton) { viewModel.updateAfterSend(option) },
                horizontalArrangement = Arrangement.spacedBy(12.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                RadioButton(selected = selected, onClick = null)
                Text(afterSendLabel(option))
            }
        }
    }
    if (settings.afterSend == AfterSend.MOVE || settings.afterSend == AfterSend.ASK) {
        MoveFolder(settings.moveFolder, viewModel::updateMoveFolder)
    }
}

@Composable
private fun MoveFolder(
    saved: String,
    onSave: (String) -> Unit,
) {
    var folder by rememberSaveable(saved) { mutableStateOf(saved) }
    val normalized = normalizeMoveFolder(folder)
    OutlinedTextField(
        value = folder,
        onValueChange = { folder = it },
        label = { Text(stringResource(R.string.move_folder_label)) },
        isError = normalized == null,
        supportingText = {
            if (normalized == null) Text(stringResource(R.string.move_folder_error))
        },
        modifier = Modifier.fillMaxWidth(),
    )
    if (normalized != null && normalized != saved) {
        Button(onClick = { onSave(normalized) }, modifier = Modifier.heightIn(min = 48.dp)) {
            Text(stringResource(R.string.save_folder_action))
        }
    }
}

@Composable
private fun ConfirmDialog(
    title: String,
    @StringRes text: Int,
    @StringRes action: Int,
    onDismiss: () -> Unit,
    onConfirm: () -> Unit,
) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(title) },
        text = { Text(stringResource(text)) },
        confirmButton = {
            TextButton(
                onClick = {
                    onDismiss()
                    onConfirm()
                },
            ) {
                Text(stringResource(action))
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) { Text(stringResource(R.string.cancel_action)) }
        },
    )
}

@Composable
private fun AccountRow(
    network: Network,
    state: SettingsUiState,
    onLink: (Network) -> Unit,
    onUnlink: () -> Unit,
    onReset: () -> Unit,
    retry: () -> Unit,
) {
    val linked = state.linkStates[network]
    val failed = state.errors[network]
    val busy = network in state.unlinking
    Row(Modifier.fillMaxWidth().heightIn(min = 56.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Text(networkLabel(network))
            if (failed != null) {
                Text(stringResource(failed), color = MaterialTheme.colorScheme.error)
            } else {
                val status =
                    when (linked) {
                        true -> R.string.linked
                        false -> R.string.not_linked
                        null -> R.string.settings_link_checking
                    }
                Text(stringResource(if (busy) R.string.unlinking else status))
            }
        }
        AccountActions(network, state, onLink, onUnlink, onReset, retry)
    }
    if (network in state.localOnlyNetworks) {
        val message = localOnlyMessage(network)
        Text(stringResource(message))
    }
    state.unlinkFailed[network]?.let {
        Text(stringResource(it), color = MaterialTheme.colorScheme.error)
    }
}

@Composable
private fun AccountActions(
    network: Network,
    state: SettingsUiState,
    onLink: (Network) -> Unit,
    onUnlink: () -> Unit,
    onReset: () -> Unit,
    retry: () -> Unit,
) {
    val linked = state.linkStates[network]
    val busy = network in state.unlinking
    val name = networkLabel(network)
    when {
        network in state.errors -> {
            Column(horizontalAlignment = Alignment.End) {
                TextButton(
                    onClick = retry,
                    modifier = Modifier.describedAs(stringResource(R.string.retry_named, name)),
                    enabled = !busy,
                ) {
                    Text(stringResource(R.string.retry_action))
                }
                if (network in state.damaged) {
                    TextButton(
                        onClick = onReset,
                        modifier = Modifier.describedAs(stringResource(R.string.reset_named, name)),
                        enabled = !busy,
                    ) {
                        Text(stringResource(R.string.reset_action))
                    }
                }
            }
        }

        linked != false && (network == Network.DISCORD || network == Network.WORDPRESS || network in photoNetworks) -> {
            TextButton(
                onClick = { onLink(network) },
                modifier = Modifier.describedAs(stringResource(R.string.manage_named, name)),
                enabled = linked != null,
            ) {
                Text(stringResource(R.string.recipient_list_manage_action))
            }
        }

        linked == true -> {
            TextButton(
                onClick = onUnlink,
                modifier = Modifier.describedAs(stringResource(R.string.unlink_named, name)),
                enabled = !busy,
            ) {
                Text(stringResource(R.string.unlink_action))
            }
        }

        linked == false -> {
            TextButton(
                onClick = { onLink(network) },
                modifier = Modifier.describedAs(stringResource(R.string.link_named, name)),
                enabled = !busy,
            ) {
                Text(stringResource(R.string.link_action))
            }
        }
    }
}

/** Repeated buttons need the network in their spoken name. */
private fun Modifier.describedAs(text: String): Modifier = semantics { contentDescription = text }

private fun localOnlyMessage(network: Network): Int =
    when (network) {
        Network.WHATSAPP -> R.string.whatsapp_local_only_unlink
        Network.SIGNAL -> R.string.signal_local_only
        Network.DISCORD -> R.string.discord_local_only
        else -> R.string.social_local_only
    }
