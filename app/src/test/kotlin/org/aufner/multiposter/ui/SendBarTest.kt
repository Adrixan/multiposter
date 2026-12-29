package org.aufner.multiposter.ui

import org.aufner.multiposter.domain.ChatTarget
import org.aufner.multiposter.domain.Network
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class SendBarTest {
    private fun row(
        id: String,
        status: TargetStatus,
        selected: Boolean = true,
    ) = TargetUiState(ChatTarget(Network.TELEGRAM, id, id), selected = selected, status = status)

    @Test
    fun failedTargetsCoverOnlySelectedTargetsOfAFinishedRun() {
        val rows =
            listOf(
                row("a", TargetStatus.SENT),
                row("b", TargetStatus.FAILED),
                row("c", TargetStatus.FAILED),
                row("d", TargetStatus.FAILED, selected = false),
            )
        assertEquals(rows.slice(1..2), failedTargets(ComposeUiState(targets = rows)))
        assertTrue(failedTargets(ComposeUiState(targets = rows, isSending = true)).isEmpty())
        assertTrue(failedTargets(ComposeUiState(targets = rows.take(1))).isEmpty())
    }
}
