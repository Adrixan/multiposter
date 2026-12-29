package org.aufner.multiposter.ui

import android.app.Activity
import android.content.ClipData
import android.content.ClipboardManager
import android.os.Build
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.input.rememberTextFieldState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SecureTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.lifecycle.ViewModelProvider.AndroidViewModelFactory
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.lifecycle.viewmodel.initializer
import androidx.lifecycle.viewmodel.viewModelFactory
import org.aufner.multiposter.BuildConfig
import org.aufner.multiposter.MultiposterApp
import org.aufner.multiposter.R
import org.aufner.multiposter.messenger.MessengerError

@Composable
fun TelegramLinkScreen(
    onBack: () -> Unit,
    onDone: () -> Unit,
) {
    val context = LocalContext.current
    val viewModel: TelegramLinkViewModel =
        viewModel(
            factory =
                viewModelFactory {
                    initializer {
                        val container = (this[AndroidViewModelFactory.APPLICATION_KEY] as MultiposterApp).container
                        TelegramLinkViewModel(container.telegramAccount)
                    }
                },
        )
    val state by viewModel.state.collectAsState()
    var diagnosisCopied by remember(state.diagnosis) { mutableStateOf(false) }
    val copyDiagnosis: () -> Unit = {
        val diag = state.diagnosis
        if (!diag.isNullOrBlank()) {
            val clipboard = context.getSystemService(ClipboardManager::class.java)
            clipboard?.setPrimaryClip(ClipData.newPlainText("Multiposter Diagnose", diag))
            diagnosisCopied = true
        }
    }
    DisposableEffect(Unit) {
        onDispose {
            if ((context as? Activity)?.isChangingConfigurations != true) {
                viewModel.cancel()
            }
        }
    }
    val passwordFieldState = rememberTextFieldState()
    LaunchedEffect(state.password) {
        if (passwordFieldState.text.toString() != state.password) {
            passwordFieldState.edit { replace(0, length, state.password) }
        }
    }
    LaunchedEffect(passwordFieldState) {
        snapshotFlow { passwordFieldState.text.toString() }.collect(viewModel::setPassword)
    }
    BackHandler {
        viewModel.cancel()
        onBack()
    }
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.telegram_link_title)) },
                navigationIcon = {
                    TextButton(
                        onClick = {
                            viewModel.cancel()
                            onBack()
                        },
                        modifier = Modifier.height(48.dp),
                    ) {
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
                .padding(24.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            TelegramLinkStepContent(
                state = state,
                viewModel = viewModel,
                passwordFieldState = passwordFieldState,
                diagnosisCopied = diagnosisCopied,
                onCopyDiagnosis = copyDiagnosis,
                onDone = onDone,
            )
            state.error?.let { Text(stringResource(errorMessage(it)), color = MaterialTheme.colorScheme.error) }
        }
    }
}

@Composable
private fun TelegramLinkStepContent(
    state: TelegramLinkUiState,
    viewModel: TelegramLinkViewModel,
    passwordFieldState: androidx.compose.foundation.text.input.TextFieldState,
    diagnosisCopied: Boolean,
    onCopyDiagnosis: () -> Unit,
    onDone: () -> Unit,
) {
    when (state.step) {
        TelegramLinkStep.PHONE -> {
            Text(stringResource(R.string.telegram_phone_explanation))
            OutlinedTextField(
                value = state.phone,
                onValueChange = viewModel::setPhone,
                label = { Text(stringResource(R.string.phone_label)) },
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Phone),
                singleLine = true,
                modifier = Modifier.fillMaxWidth(),
            )
            if (state.error == MessengerError.MYORG_UNAVAILABLE) {
                MyOrgRecoveryActions(
                    isLoading = state.isLoading,
                    showCopyDiagnosis = state.diagnosis != null,
                    diagnosisCopied = diagnosisCopied,
                    onRetry = viewModel::submitPhone,
                    onManual = { viewModel.showManualForm() },
                    onCopyDiagnosis = onCopyDiagnosis,
                )
            } else {
                PrimaryStepButton(
                    state.isLoading,
                    stringResource(R.string.continue_action),
                    viewModel::submitPhone,
                )
            }
        }

        TelegramLinkStep.MY_ORG_CODE -> {
            Text(stringResource(R.string.telegram_myorg_code_explanation))
            OutlinedTextField(
                value = state.code,
                onValueChange = viewModel::setCode,
                label = { Text(stringResource(R.string.code_label)) },
                keyboardOptions = myOrgCodeKeyboardOptions,
                singleLine = true,
                modifier = Modifier.fillMaxWidth(),
            )
            if (state.error == MessengerError.MYORG_UNAVAILABLE) {
                MyOrgRecoveryActions(
                    isLoading = state.isLoading,
                    showCopyDiagnosis = state.diagnosis != null,
                    diagnosisCopied = diagnosisCopied,
                    onRetry = viewModel::submitMyOrgCode,
                    onManual = { viewModel.showManualForm() },
                    onCopyDiagnosis = onCopyDiagnosis,
                )
            } else {
                TextButton(
                    onClick = { viewModel.showManualForm() },
                    enabled = !state.isLoading,
                    modifier = Modifier.height(48.dp),
                ) {
                    Text(stringResource(R.string.telegram_manual_link))
                }
                PrimaryStepButton(
                    state.isLoading,
                    stringResource(R.string.continue_action),
                    viewModel::submitMyOrgCode,
                )
            }
        }

        TelegramLinkStep.MY_ORG_APP_RETRY -> {
            Text(stringResource(R.string.telegram_myorg_retry_explanation))
            MyOrgRecoveryActions(
                isLoading = state.isLoading,
                showCopyDiagnosis = state.diagnosis != null,
                diagnosisCopied = diagnosisCopied,
                onRetry = viewModel::submitMyOrgCode,
                onManual = { viewModel.showManualForm() },
                onCopyDiagnosis = onCopyDiagnosis,
            )
        }

        TelegramLinkStep.MANUAL_APP -> {
            if (state.manualFallbackExplanation) Text(stringResource(R.string.telegram_manual_fallback_note))
            Text(stringResource(R.string.telegram_manual_explanation))
            OutlinedTextField(
                value = state.apiId,
                onValueChange = { viewModel.setManualCredentials(it, state.apiHash) },
                label = { Text(stringResource(R.string.telegram_api_id_label)) },
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                singleLine = true,
                modifier = Modifier.fillMaxWidth(),
            )
            OutlinedTextField(
                value = state.apiHash,
                onValueChange = { viewModel.setManualCredentials(state.apiId, it) },
                label = { Text(stringResource(R.string.telegram_api_hash_label)) },
                singleLine = true,
                modifier = Modifier.fillMaxWidth(),
            )
            PrimaryStepButton(
                state.isLoading,
                stringResource(R.string.continue_action),
                viewModel::submitManualCredentials,
            )
        }

        TelegramLinkStep.LOGIN_CODE -> {
            Text(
                stringResource(
                    if (state.usedMyOrg) {
                        R.string.telegram_login_code_after_myorg_explanation
                    } else {
                        R.string.telegram_login_code_explanation
                    },
                ),
            )
            OutlinedTextField(
                value = state.code,
                onValueChange = viewModel::setCode,
                label = { Text(stringResource(R.string.code_label)) },
                keyboardOptions = loginCodeKeyboardOptions,
                singleLine = true,
                modifier = Modifier.fillMaxWidth(),
            )
            PrimaryStepButton(
                state.isLoading,
                stringResource(R.string.continue_action),
                viewModel::submitLoginCode,
            )
        }

        TelegramLinkStep.PASSWORD -> {
            Text(stringResource(R.string.telegram_password_explanation))
            SecureTextField(
                state = passwordFieldState,
                label = { Text(stringResource(R.string.password_label)) },
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                modifier = Modifier.fillMaxWidth(),
            )
            PrimaryStepButton(
                state.isLoading,
                stringResource(R.string.continue_action),
                viewModel::submitPassword,
            )
        }

        TelegramLinkStep.DONE -> {
            Text(stringResource(R.string.telegram_link_done))
            Button(onClick = onDone, modifier = Modifier.fillMaxWidth().height(52.dp)) {
                Text(stringResource(R.string.done_action))
            }
        }
    }
}

@Composable
fun WhatsAppLinkScreen(
    onBack: () -> Unit,
    onDone: () -> Unit,
) {
    val context = LocalContext.current
    val viewModel: WhatsAppLinkViewModel =
        viewModel(
            factory =
                viewModelFactory {
                    initializer {
                        val container = (this[AndroidViewModelFactory.APPLICATION_KEY] as MultiposterApp).container
                        WhatsAppLinkViewModel(
                            container.whatsappAccount,
                            container.pairingKeepAlive,
                            appInfo(),
                        )
                    }
                },
        )
    val state by viewModel.state.collectAsState()
    BackHandler {
        viewModel.cancelPairing()
        onBack()
    }
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.whatsapp_link_title)) },
                navigationIcon = {
                    TextButton(
                        onClick = {
                            viewModel.cancelPairing()
                            onBack()
                        },
                        modifier = Modifier.height(48.dp),
                    ) {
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
                .padding(24.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            when (state.step) {
                WhatsAppLinkStep.PHONE -> {
                    Text(stringResource(R.string.whatsapp_phone_explanation))
                    OutlinedTextField(
                        value = state.phone,
                        onValueChange = viewModel::setPhone,
                        label = { Text(stringResource(R.string.phone_label)) },
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Phone),
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    PrimaryStepButton(state.isLoading, stringResource(R.string.pair_action), viewModel::startPairing)
                }

                WhatsAppLinkStep.PAIRING -> {
                    if (state.isNewCode) Text(stringResource(R.string.whatsapp_new_code))
                    Text(stringResource(R.string.whatsapp_pairing_steps))
                    Text(
                        state.pairCode,
                        style = MaterialTheme.typography.displaySmall.copy(fontFamily = FontFamily.Monospace),
                    )
                    TextButton(
                        onClick = {
                            val clipboard = context.getSystemService(ClipboardManager::class.java)
                            clipboard?.setPrimaryClip(ClipData.newPlainText("Multiposter", state.pairCode))
                        },
                    ) {
                        Text(stringResource(R.string.copy_code_action))
                    }
                    Text(stringResource(R.string.whatsapp_code_validity))
                    Text(
                        stringResource(
                            if (state.staysConnected) {
                                R.string.whatsapp_background_ok
                            } else {
                                R.string.whatsapp_background_refused
                            },
                        ),
                    )
                    CircularProgressIndicator()
                    Text(stringResource(R.string.whatsapp_waiting_for_pair))
                }

                WhatsAppLinkStep.DONE -> {
                    Text(stringResource(R.string.whatsapp_link_done))
                    val finish = {
                        viewModel.cancelPairing() // the next visit starts with the phone number again
                        onDone()
                    }
                    Button(onClick = finish, modifier = Modifier.fillMaxWidth().height(52.dp)) {
                        Text(stringResource(R.string.done_action))
                    }
                }
            }
            state.error?.let { Text(stringResource(errorMessage(it)), color = MaterialTheme.colorScheme.error) }
            state.diagnosis?.let { WhatsAppDiagnosis(it) }
        }
    }
}

private fun appInfo(): String =
    "Multiposter ${BuildConfig.VERSION_NAME} (${BuildConfig.VERSION_CODE})\n" +
        "Android ${Build.VERSION.RELEASE} (API ${Build.VERSION.SDK_INT}), ${Build.MANUFACTURER}"

@Composable
private fun WhatsAppDiagnosis(diagnosis: String) {
    val context = LocalContext.current
    var copied by remember(diagnosis) { mutableStateOf(false) }
    OutlinedButton(
        onClick = {
            val clipboard = context.getSystemService(ClipboardManager::class.java)
            clipboard?.setPrimaryClip(ClipData.newPlainText("Multiposter Diagnose", diagnosis))
            copied = true
        },
        modifier = Modifier.fillMaxWidth().height(52.dp),
    ) {
        Text(stringResource(R.string.telegram_copy_diagnosis))
    }
    if (copied) Text(stringResource(R.string.telegram_diagnosis_copied))
    Text(stringResource(R.string.whatsapp_diagnosis_note), style = MaterialTheme.typography.bodySmall)
    Text(diagnosis, style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace))
}

@Composable
private fun MyOrgRecoveryActions(
    isLoading: Boolean,
    showCopyDiagnosis: Boolean,
    diagnosisCopied: Boolean,
    onRetry: () -> Unit,
    onManual: () -> Unit,
    onCopyDiagnosis: () -> Unit,
) {
    PrimaryStepButton(isLoading, stringResource(R.string.retry_action), onRetry)
    OutlinedButton(
        onClick = onManual,
        enabled = !isLoading,
        modifier = Modifier.fillMaxWidth().height(52.dp),
    ) {
        Text(stringResource(R.string.telegram_manual_link))
    }
    if (showCopyDiagnosis) {
        TextButton(
            onClick = onCopyDiagnosis,
            enabled = !isLoading,
            modifier = Modifier.fillMaxWidth().height(48.dp),
        ) {
            Text(stringResource(R.string.telegram_copy_diagnosis))
        }
        if (diagnosisCopied) {
            Text(stringResource(R.string.telegram_diagnosis_copied))
        }
    }
}

@Composable
private fun PrimaryStepButton(
    isLoading: Boolean,
    label: String,
    onClick: () -> Unit,
) {
    Button(
        onClick = onClick,
        enabled = !isLoading,
        modifier = Modifier.fillMaxWidth().height(52.dp),
    ) {
        if (isLoading) {
            CircularProgressIndicator()
        } else {
            Text(label)
        }
    }
    if (isLoading) Spacer(Modifier.height(4.dp))
}

private val whatsAppErrorMessages =
    mapOf(
        MessengerError.WHATSAPP_NETWORK to R.string.whatsapp_error_network,
        MessengerError.WHATSAPP_CODE_REFUSED to R.string.whatsapp_error_code_refused,
        MessengerError.WHATSAPP_CODE_EXPIRED to R.string.whatsapp_error_code_expired,
        MessengerError.WHATSAPP_DISCONNECTED to R.string.whatsapp_error_disconnected,
        MessengerError.WHATSAPP_EXCHANGE to R.string.whatsapp_error_exchange,
        MessengerError.WHATSAPP_LOGIN to R.string.whatsapp_error_login,
        MessengerError.WHATSAPP_PASSKEY to R.string.whatsapp_error_passkey,
        MessengerError.WHATSAPP_OUTDATED to R.string.whatsapp_error_outdated,
        MessengerError.WHATSAPP_BLOCKED to R.string.whatsapp_error_blocked,
        MessengerError.WHATSAPP_REJECTED to R.string.whatsapp_error_rejected,
        MessengerError.WHATSAPP_OTHER_ACCOUNT to R.string.whatsapp_error_other_account,
        MessengerError.WHATSAPP_STORE to R.string.whatsapp_error_store,
    )

private fun errorMessage(error: MessengerError): Int = whatsAppErrorMessages[error] ?: commonErrorMessage(error)

private fun commonErrorMessage(error: MessengerError): Int =
    when (error) {
        MessengerError.BAD_PHONE -> R.string.link_error_bad_phone
        MessengerError.CODE_INVALID -> R.string.link_error_code
        MessengerError.PASSWORD_INVALID -> R.string.link_error_password
        MessengerError.TOO_MANY_TRIES -> R.string.link_error_too_many_tries
        MessengerError.APP_REJECTED -> R.string.link_error_app_rejected
        MessengerError.TIMEOUT -> R.string.link_error_timeout
        MessengerError.MYORG_NETWORK -> R.string.link_error_myorg_network
        MessengerError.MYORG_SIGNED_OUT -> R.string.link_error_myorg_signed_out
        MessengerError.MYORG_UNAVAILABLE -> R.string.link_error_myorg_unavailable
        MessengerError.NOT_AUTHORIZED, MessengerError.NOT_LINKED -> R.string.link_error_not_linked
        else -> R.string.link_error_generic
    }

internal val myOrgCodeKeyboardOptions =
    KeyboardOptions(
        capitalization = KeyboardCapitalization.None,
        autoCorrectEnabled = false,
        keyboardType = KeyboardType.Ascii,
    )

internal val loginCodeKeyboardOptions =
    KeyboardOptions(keyboardType = KeyboardType.NumberPassword)
