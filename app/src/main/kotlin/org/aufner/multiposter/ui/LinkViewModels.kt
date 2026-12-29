package org.aufner.multiposter.ui

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import org.aufner.multiposter.messenger.KeepAliveState
import org.aufner.multiposter.messenger.MessengerError
import org.aufner.multiposter.messenger.MessengerException
import org.aufner.multiposter.messenger.PairingKeepAlive
import org.aufner.multiposter.messenger.TelegramAccount
import org.aufner.multiposter.messenger.TelegramSignInResult
import org.aufner.multiposter.messenger.WhatsAppAccount

enum class TelegramLinkStep { PHONE, MY_ORG_CODE, MY_ORG_APP_RETRY, MANUAL_APP, LOGIN_CODE, PASSWORD, DONE }

data class TelegramLinkUiState(
    val step: TelegramLinkStep = TelegramLinkStep.PHONE,
    val isLoading: Boolean = true,
    val appIsSetUp: Boolean = false,
    val usedMyOrg: Boolean = false,
    val myOrgLoggedIn: Boolean = false,
    val phone: String = "",
    val code: String = "",
    val apiId: String = "",
    val apiHash: String = "",
    val password: String = "",
    val error: MessengerError? = null,
    val diagnosis: String? = null,
    val manualFallbackExplanation: Boolean = false,
)

class TelegramLinkViewModel(
    private val account: TelegramAccount,
) : ViewModel() {
    private val mutableState = MutableStateFlow(TelegramLinkUiState())
    val state: StateFlow<TelegramLinkUiState> = mutableState.asStateFlow()
    private var activeCall: Job? = null

    init {
        launchCall {
            try {
                val appIsSetUp = account.hasApp()
                mutableState.value =
                    mutableState.value.copy(
                        isLoading = false,
                        appIsSetUp = appIsSetUp,
                    )
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                mutableState.value = mutableState.value.copy(isLoading = false, error = MessengerError.OTHER)
            }
        }
    }

    fun setPhone(phone: String) {
        mutableState.value = mutableState.value.copy(phone = phone, error = null, diagnosis = null)
    }

    fun submitPhone() {
        if (mutableState.value.isLoading) return
        launchCall {
            val current = mutableState.value
            runCall {
                if (current.appIsSetUp) {
                    account.requestLoginCode(current.phone)
                    mutableState.value =
                        mutableState.value.copy(
                            step = TelegramLinkStep.LOGIN_CODE,
                            phone = "",
                            code = "",
                            error = null,
                            diagnosis = null,
                        )
                } else {
                    account.requestMyOrgCode(current.phone)
                    mutableState.value =
                        mutableState.value.copy(
                            step = TelegramLinkStep.MY_ORG_CODE,
                            myOrgLoggedIn = false,
                            code = "",
                            error = null,
                            diagnosis = null,
                        )
                }
            }
        }
    }

    fun setCode(code: String) {
        mutableState.value = mutableState.value.copy(code = code, error = null, diagnosis = null)
    }

    fun submitMyOrgCode() {
        val current = mutableState.value
        if (current.isLoading) return
        launchCall {
            runCall {
                if (!mutableState.value.myOrgLoggedIn) {
                    account.loginMyOrg(current.code)
                    mutableState.value =
                        mutableState.value.copy(
                            myOrgLoggedIn = true,
                            code = "",
                        )
                }
                account.fetchMyOrgApp()
                mutableState.value =
                    mutableState.value.copy(
                        step = TelegramLinkStep.PHONE,
                        appIsSetUp = true,
                        usedMyOrg = true,
                        myOrgLoggedIn = false,
                        code = "",
                        diagnosis = null,
                    )
                account.requestLoginCode(current.phone)
                mutableState.value =
                    mutableState.value.copy(
                        step = TelegramLinkStep.LOGIN_CODE,
                        appIsSetUp = true,
                        usedMyOrg = true,
                        myOrgLoggedIn = false,
                        phone = "",
                        code = "",
                        error = null,
                        diagnosis = null,
                    )
            }
        }
    }

    fun showManualForm(explain: Boolean = false) {
        activeCall?.cancel()
        activeCall = null
        account.cancelLinking()
        mutableState.value =
            mutableState.value.copy(
                step = TelegramLinkStep.MANUAL_APP,
                isLoading = false,
                myOrgLoggedIn = false,
                error = null,
                diagnosis = null,
                manualFallbackExplanation = explain,
            )
    }

    fun setManualCredentials(
        apiId: String,
        apiHash: String,
    ) {
        mutableState.value = mutableState.value.copy(apiId = apiId, apiHash = apiHash, error = null)
    }

    fun submitManualCredentials() {
        val current = mutableState.value
        launchCall {
            runCall {
                val apiId =
                    current.apiId.toLongOrNull()
                        ?: throw IllegalArgumentException("Invalid Telegram API credentials.")
                account.saveManualApp(apiId, current.apiHash)
                mutableState.value =
                    mutableState.value.copy(
                        step = TelegramLinkStep.PHONE,
                        appIsSetUp = true,
                        usedMyOrg = false,
                        apiId = "",
                        apiHash = "",
                    )
                account.requestLoginCode(current.phone)
                mutableState.value =
                    mutableState.value.copy(
                        step = TelegramLinkStep.LOGIN_CODE,
                        appIsSetUp = true,
                        usedMyOrg = false,
                        phone = "",
                        apiId = "",
                        apiHash = "",
                        error = null,
                        manualFallbackExplanation = false,
                    )
            }
        }
    }

    fun submitLoginCode() {
        val current = mutableState.value
        launchCall {
            runCall {
                val result = account.signIn(current.code)
                mutableState.value =
                    mutableState.value.copy(
                        step =
                            if (result == TelegramSignInResult.NEEDS_PASSWORD) {
                                TelegramLinkStep.PASSWORD
                            } else {
                                TelegramLinkStep.DONE
                            },
                        code = "",
                        phone = if (result == TelegramSignInResult.DONE) "" else current.phone,
                        error = null,
                    )
            }
        }
    }

    fun setPassword(password: String) {
        mutableState.value = mutableState.value.copy(password = password, error = null)
    }

    fun submitPassword() {
        val current = mutableState.value
        launchCall {
            runCall {
                account.checkPassword(current.password)
                mutableState.value =
                    mutableState.value.copy(step = TelegramLinkStep.DONE, phone = "", password = "", error = null)
            }
        }
    }

    fun cancel() {
        activeCall?.cancel()
        activeCall = null
        account.cancelLinking()
        mutableState.value =
            TelegramLinkUiState(
                isLoading = false,
                appIsSetUp = mutableState.value.appIsSetUp,
            )
    }

    override fun onCleared() {
        cancel()
    }

    private fun launchCall(block: suspend () -> Unit) {
        activeCall?.cancel()
        activeCall = viewModelScope.launch { block() }
    }

    private suspend fun runCall(block: suspend () -> Unit) {
        mutableState.value = mutableState.value.copy(isLoading = true, error = null, diagnosis = null)
        try {
            block()
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (exception: MessengerException) {
            currentCoroutineContext().ensureActive()
            val current = mutableState.value
            val nextStep =
                when {
                    exception.kind == MessengerError.MYORG_SIGNED_OUT -> TelegramLinkStep.PHONE
                    current.myOrgLoggedIn -> TelegramLinkStep.MY_ORG_APP_RETRY
                    else -> current.step
                }
            mutableState.value =
                current.copy(
                    step = nextStep,
                    isLoading = false,
                    myOrgLoggedIn = current.myOrgLoggedIn && exception.kind != MessengerError.MYORG_SIGNED_OUT,
                    error = exception.kind,
                    diagnosis = if (exception.kind == MessengerError.MYORG_UNAVAILABLE) exception.diagnosis else null,
                )
        } catch (_: Exception) {
            currentCoroutineContext().ensureActive()
            mutableState.value =
                mutableState.value.copy(
                    isLoading = false,
                    error = MessengerError.OTHER,
                )
        } finally {
            if (mutableState.value.isLoading) {
                mutableState.value = mutableState.value.copy(isLoading = false)
            }
        }
    }
}

enum class WhatsAppLinkStep { PHONE, PAIRING, DONE }

data class WhatsAppLinkUiState(
    val step: WhatsAppLinkStep = WhatsAppLinkStep.PHONE,
    val isLoading: Boolean = false,
    val phone: String = "",
    val pairCode: String = "",
    val isNewCode: Boolean = false,
    /** False when Android refused to keep the app running while the user is in WhatsApp. */
    val staysConnected: Boolean = false,
    val error: MessengerError? = null,
    val diagnosis: String? = null,
)

/** [appInfo] heads the diagnosis: app and Android version. */
class WhatsAppLinkViewModel(
    private val account: WhatsAppAccount,
    private val keepAlive: PairingKeepAlive,
    private val appInfo: String,
) : ViewModel() {
    private val mutableState = MutableStateFlow(WhatsAppLinkUiState())
    val state: StateFlow<WhatsAppLinkUiState> = mutableState.asStateFlow()
    private var pairingJob: Job? = null

    fun setPhone(phone: String) {
        mutableState.value = mutableState.value.copy(phone = phone, error = null, diagnosis = null)
    }

    fun startPairing() {
        val phone = mutableState.value.phone
        val previous = pairingJob
        previous?.cancel()
        account.cancelPairing()
        mutableState.value = WhatsAppLinkUiState(isLoading = true, phone = phone)
        pairingJob =
            viewModelScope.launch {
                previous?.join() // it still has to stop the service
                val attempt = keepAlive.start()
                val watcher = launch { keepAlive.state.collect(::showProtection) }
                try {
                    // The code is only useful once the app may leave the foreground, or the screen says it may not.
                    withTimeoutOrNull(KEEP_ALIVE_ANSWER_MS) {
                        keepAlive.state.first { it != KeepAliveState.REQUESTED }
                    }
                    pair(phone)
                    mutableState.value = WhatsAppLinkUiState(step = WhatsAppLinkStep.DONE)
                } catch (cancelled: CancellationException) {
                    throw cancelled // whoever cancelled has closed the client; a new one may be in use by now
                } catch (exception: MessengerException) {
                    currentCoroutineContext().ensureActive()
                    showFailure(phone, exception)
                } catch (_: Exception) {
                    currentCoroutineContext().ensureActive()
                    showFailure(phone, MessengerException(MessengerError.OTHER))
                } finally {
                    watcher.cancel()
                    keepAlive.stop(attempt)
                }
            }
    }

    private fun showProtection(state: KeepAliveState) {
        mutableState.value = mutableState.value.copy(staysConnected = state == KeepAliveState.RUNNING)
    }

    private suspend fun pair(phone: String) {
        try {
            showCode(account.pairCode(phone), isNew = false)
            while (!pairedWithShownCode()) {
                showCode(account.refreshPairCode(), isNew = true)
            }
        } catch (exception: MessengerException) {
            if (exception.kind != MessengerError.WHATSAPP_ALREADY_LINKED) throw exception
        }
    }

    /** False when WhatsApp asks for a new code. */
    private suspend fun pairedWithShownCode(): Boolean =
        try {
            account.awaitPaired()
            true
        } catch (exception: MessengerException) {
            if (exception.kind != MessengerError.WHATSAPP_REFRESH) throw exception
            false
        }

    private fun showCode(
        code: String,
        isNew: Boolean,
    ) {
        mutableState.value =
            mutableState.value.copy(
                step = WhatsAppLinkStep.PAIRING,
                pairCode = code,
                isNewCode = isNew,
            )
    }

    private fun showFailure(
        phone: String,
        failure: MessengerException,
    ) {
        mutableState.value =
            WhatsAppLinkUiState(
                phone = phone,
                error = failure.kind,
                diagnosis = if (failure.kind == MessengerError.BAD_PHONE) null else diagnosis(failure),
            )
    }

    private fun diagnosis(failure: MessengerException): String =
        listOfNotNull(
            appInfo,
            "background service: ${keepAlive.state.value.text}",
            "error=${failure.kind}",
            failure.diagnosis,
        ).joinToString("\n")

    /** Ends a running pairing and resets the screen. */
    fun cancelPairing() {
        pairingJob?.cancel()
        account.cancelPairing()
        mutableState.value = WhatsAppLinkUiState()
    }

    override fun onCleared() {
        cancelPairing()
    }

    private companion object {
        /** Android answers within milliseconds; after this the code comes with the warning. */
        const val KEEP_ALIVE_ANSWER_MS = 3_000L
    }
}
