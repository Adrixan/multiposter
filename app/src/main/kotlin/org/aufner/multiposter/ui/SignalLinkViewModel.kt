package org.aufner.multiposter.ui

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.aufner.multiposter.R
import org.aufner.multiposter.messenger.PairingKeepAlive
import org.aufner.multiposter.messenger.SignalAccount
import org.aufner.multiposter.messenger.SignalError
import org.aufner.multiposter.messenger.SignalException
import java.io.File
import kotlin.time.Duration.Companion.minutes

internal sealed interface SignalLinkState {
    data object Starting : SignalLinkState

    class Waiting(
        val code: SignalCode,
        val share: SignalShare,
    ) : SignalLinkState

    data object Linked : SignalLinkState

    data object Expired : SignalLinkState

    class Failed(
        val message: Int,
    ) : SignalLinkState
}

internal class SignalLinkViewModel(
    private val account: SignalAccount,
    private val keepAlive: PairingKeepAlive,
    private val newShare: () -> SignalShare,
    private val io: CoroutineDispatcher = Dispatchers.IO,
) : ViewModel() {
    private val mutableState = MutableStateFlow<SignalLinkState>(SignalLinkState.Starting)
    val state = mutableState.asStateFlow()
    val background = keepAlive.state
    private var operation: Job? = null

    fun enter() {
        if (operation == null) newCode()
    }

    fun newCode() {
        operation?.cancel()
        mutableState.value = SignalLinkState.Starting
        operation =
            viewModelScope.launch {
                val attempt = keepAlive.start()
                val share = newShare()
                // mautrix-signal pkg/connector/login.go documents a 60-second server timeout.
                // Retire the image even if device registration is still finishing after a scan.
                val expiry =
                    launch(start = CoroutineStart.LAZY) {
                        try {
                            delay(1.minutes)
                            mutableState.value = SignalLinkState.Expired
                        } finally {
                            // Delete on cancellation too, without waiting for the Go socket to close.
                            withContext(NonCancellable + io) { share.close() }
                        }
                    }
                try {
                    account.link { address ->
                        expiry.start()
                        val code = SignalCode(address)
                        withContext(Dispatchers.Main.immediate) {
                            if (state.value == SignalLinkState.Starting) {
                                mutableState.value = SignalLinkState.Waiting(code, share)
                            }
                        }
                    }
                    mutableState.value = SignalLinkState.Linked
                } catch (cancelled: CancellationException) {
                    throw cancelled
                } catch (failure: SignalException) {
                    currentCoroutineContext().ensureActive()
                    if (failure.kind == SignalError.LINK_EXPIRED) {
                        mutableState.value = SignalLinkState.Expired
                    } else {
                        fail(failure.kind.messageRes)
                    }
                } catch (_: Exception) {
                    currentCoroutineContext().ensureActive()
                    fail(R.string.signal_unknown)
                } finally {
                    expiry.cancel()
                    keepAlive.stop(attempt)
                    withContext(NonCancellable + io) { share.close() }
                }
            }
    }

    private fun fail(message: Int) {
        // A later socket timeout must not replace the more specific expiry notice.
        if (state.value !is SignalLinkState.Expired && state.value !is SignalLinkState.Failed) {
            mutableState.value = SignalLinkState.Failed(message)
        }
    }

    suspend fun share(waiting: SignalLinkState.Waiting): File? {
        if (state.value !== waiting) return null
        val file = withContext(io) { waiting.share.write(waiting.code) }
        return file.takeIf { state.value === waiting }
    }

    fun leave() {
        operation?.cancel()
        operation = null
        mutableState.value = SignalLinkState.Starting
    }

    override fun onCleared() = leave()
}
