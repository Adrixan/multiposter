package org.aufner.multiposter.fakes

import kotlinx.coroutines.CompletableDeferred
import org.aufner.multiposter.messenger.SignalClient
import org.aufner.multiposter.messenger.SignalError
import org.aufner.multiposter.messenger.SignalException

internal open class FakeSignalClient : SignalClient {
    var linked = false
    var failure: SignalError? = null
    val confirmation = CompletableDeferred<Unit>()
    var closes = 0
    var links = 0
    var sends = 0
    var logouts = 0

    override fun linked(): Boolean {
        checkFailure()
        return linked
    }

    override fun linkURL(): String {
        links++
        return "sgnl://linkdevice?uuid=test"
    }

    override suspend fun waitLinked() {
        confirmation.await()
        linked = true
    }

    override fun groupsJSON(): String =
        """[{"id":"2","title":"Z","kind":"chat"},{"id":"1","title":"A","kind":"group"}]"""

    override fun sendPhoto(
        id: String,
        path: String,
        caption: String,
    ) {
        sends++
        checkFailure()
    }

    override fun logOut() {
        logouts++
        checkFailure()
        linked = false
    }

    override fun close() {
        closes++
    }

    private fun checkFailure() {
        failure?.let { throw SignalException(it) }
    }
}
