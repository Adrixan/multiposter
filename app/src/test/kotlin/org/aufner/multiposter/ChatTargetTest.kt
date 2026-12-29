package org.aufner.multiposter

import org.aufner.multiposter.domain.ChatTarget
import org.aufner.multiposter.domain.Network
import org.junit.Assert.assertEquals
import org.junit.Test

class ChatTargetTest {
    @Test
    fun keyCombinesNetworkAndId() {
        assertEquals("WHATSAPP:123@g.us", ChatTarget(Network.WHATSAPP, "123@g.us", "Familie").key)
    }
}
