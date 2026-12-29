package org.aufner.multiposter.fakes

import org.aufner.multiposter.domain.ChatTarget
import org.aufner.multiposter.domain.Messenger
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.SendOutcome
import java.io.File

class FakeMessenger(
    override val network: Network,
    var linked: Boolean = true,
    var groups: List<ChatTarget> = emptyList(),
    private val sendOrder: MutableList<String>? = null,
) : Messenger {
    val sentTargets = mutableListOf<String>()
    val sentFiles = mutableListOf<File>()
    val sentCaptions = mutableListOf<String>()
    val outcomes = mutableMapOf<String, ArrayDeque<SendOutcome>>()

    override suspend fun isLinked(): Boolean = linked

    override suspend fun listGroups(): List<ChatTarget> = groups

    override suspend fun sendPhoto(
        target: ChatTarget,
        jpeg: File,
        caption: String,
    ): SendOutcome {
        sentTargets += target.id
        sendOrder?.add(target.id)
        sentFiles += jpeg
        sentCaptions += caption
        return outcomes[target.id]?.removeFirstOrNull() ?: SendOutcome.Sent
    }
}
