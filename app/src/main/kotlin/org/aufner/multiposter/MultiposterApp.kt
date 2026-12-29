package org.aufner.multiposter

import android.app.Application
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import org.aufner.multiposter.ui.SignalShare

/** Holds the hand-written dependency container. */
class MultiposterApp : Application() {
    lateinit var container: AppContainer
        private set

    override fun onCreate() {
        super.onCreate()
        container = AppContainer(this)
        CoroutineScope(Dispatchers.IO).launch { SignalShare.clearStale(cacheDir) }
    }
}
