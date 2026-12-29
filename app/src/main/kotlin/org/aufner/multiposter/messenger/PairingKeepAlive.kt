package org.aufner.multiposter.messenger

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.IBinder
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import org.aufner.multiposter.R

/** [text] goes into the diagnosis. */
enum class KeepAliveState(
    val text: String,
) {
    STOPPED("stopped"),
    REQUESTED("requested"),
    RUNNING("running"),
    START_REFUSED("start refused"),
    FOREGROUND_REFUSED("foreground refused"),
    TIMED_OUT("timed out"),
}

/**
 * Keeps process and network alive while the user confirms pairing in WhatsApp or Signal on the same phone. Without it
 * Android freezes the app in the background, and the phone's answer never reaches the pairing connection.
 */
interface PairingKeepAlive {
    /** State of the latest attempt; only [KeepAliveState.RUNNING] protects the app in the background. */
    val state: StateFlow<KeepAliveState>

    /** Requests protection and returns the attempt for [stop]. [state] is REQUESTED until Android has answered. */
    fun start(): Int

    /** Does nothing when a later attempt has started meanwhile. */
    fun stop(attempt: Int)
}

/** Which attempt is current and how it fares. Answers for earlier attempts are ignored. Main thread only. */
internal class KeepAliveAttempts {
    private val mutableState = MutableStateFlow(KeepAliveState.STOPPED)
    val state: StateFlow<KeepAliveState> = mutableState.asStateFlow()
    private var current = 0

    fun begin(): Int {
        mutableState.value = KeepAliveState.REQUESTED
        return ++current
    }

    fun isCurrent(attempt: Int): Boolean = attempt == current

    fun report(
        attempt: Int,
        state: KeepAliveState,
    ) {
        if (isCurrent(attempt)) mutableState.value = state
    }

    /** The service ended; a refusal or timeout stays visible as the reason. */
    fun ended(attempt: Int) {
        if (mutableState.value == KeepAliveState.RUNNING) report(attempt, KeepAliveState.STOPPED)
    }
}

class PairingServiceKeepAlive(
    private val context: Context,
) : PairingKeepAlive {
    override val state: StateFlow<KeepAliveState> get() = PairingService.attempts.state

    override fun start(): Int {
        val attempt = PairingService.attempts.begin()
        try {
            // Not startForegroundService: the app is visible here, and a late start must not crash it.
            context.startService(serviceIntent().putExtra(PairingService.EXTRA_ATTEMPT, attempt))
        } catch (_: IllegalStateException) {
            PairingService.attempts.report(attempt, KeepAliveState.START_REFUSED)
        } catch (_: SecurityException) {
            PairingService.attempts.report(attempt, KeepAliveState.START_REFUSED)
        }
        return attempt
    }

    override fun stop(attempt: Int) {
        if (PairingService.attempts.isCurrent(attempt)) context.stopService(serviceIntent())
    }

    private fun serviceIntent() = Intent(context, PairingService::class.java)
}

/** Foreground service without work of its own; the pairing runs in the view model. */
class PairingService : Service() {
    private var attempt = 0

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(
        intent: Intent?,
        flags: Int,
        startId: Int,
    ): Int {
        attempt = intent?.getIntExtra(EXTRA_ATTEMPT, 0) ?: 0
        val result =
            try {
                ServiceCompat.startForeground(
                    this,
                    NOTIFICATION_ID,
                    notification(),
                    ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC,
                )
                KeepAliveState.RUNNING
            } catch (_: IllegalStateException) {
                stopSelf()
                KeepAliveState.FOREGROUND_REFUSED
            } catch (_: SecurityException) {
                stopSelf()
                KeepAliveState.FOREGROUND_REFUSED
            }
        attempts.report(attempt, result)
        return START_NOT_STICKY
    }

    override fun onTimeout(
        startId: Int,
        fgsType: Int,
    ) {
        attempts.report(attempt, KeepAliveState.TIMED_OUT)
        stopSelf()
    }

    override fun onDestroy() {
        attempts.ended(attempt)
        super.onDestroy()
    }

    private fun notification() =
        NotificationCompat
            .Builder(this, createChannel())
            .setSmallIcon(R.drawable.ic_link)
            .setContentTitle(getString(R.string.pairing_notification_title))
            .setContentText(getString(R.string.pairing_notification_text))
            .setCategory(NotificationCompat.CATEGORY_PROGRESS)
            .setOngoing(true)
            .setForegroundServiceBehavior(NotificationCompat.FOREGROUND_SERVICE_IMMEDIATE)
            .setContentIntent(openApp())
            .build()

    private fun createChannel(): String {
        val channel =
            NotificationChannel(
                CHANNEL_ID,
                getString(R.string.pairing_notification_channel),
                NotificationManager.IMPORTANCE_LOW,
            )
        getSystemService(NotificationManager::class.java).createNotificationChannel(channel)
        return CHANNEL_ID
    }

    private fun openApp(): PendingIntent? =
        packageManager.getLaunchIntentForPackage(packageName)?.let { launch ->
            PendingIntent.getActivity(this, 0, launch, PendingIntent.FLAG_IMMUTABLE)
        }

    companion object {
        private const val CHANNEL_ID = "pairing"
        private const val NOTIFICATION_ID = 1

        internal const val EXTRA_ATTEMPT = "attempt"
        internal val attempts = KeepAliveAttempts()
    }
}
