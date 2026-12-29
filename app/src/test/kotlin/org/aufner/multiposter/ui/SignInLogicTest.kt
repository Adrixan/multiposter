package org.aufner.multiposter.ui

import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.photoNetworks
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test

class SignInLogicTest {
    @Test
    fun onlyAFinishedSignInYieldsASession() {
        assertNull(sessionFrom(Network.X, null))
        assertNull(sessionFrom(Network.X, "guest_id=1; ct0=b"))
        assertNull(sessionFrom(Network.X, "auth_token=; ct0=b"))
        assertNull(sessionFrom(Network.X, "my_auth_token=a; ct0=b"))
        assertEquals("auth_token=a; ct0=b", sessionFrom(Network.X, "guest_id=1; ct0=b;auth_token=a; lang=de"))
        for (network in listOf(Network.THREADS, Network.INSTAGRAM)) {
            assertNull(sessionFrom(network, "csrftoken=c; mid=m"))
            assertEquals("sessionid=1%3Ax; csrftoken=c", sessionFrom(network, "csrftoken=\"c\"; sessionid=1%3Ax"))
        }
        val visitor = "_pinterest_sess=TWc9PQ==; csrftoken=c"
        assertNull(sessionFrom(Network.PINTEREST, visitor))
        assertNull(sessionFrom(Network.PINTEREST, "$visitor; _auth=0"))
        assertEquals(visitor, sessionFrom(Network.PINTEREST, "_auth=1; $visitor"))
        assertNull(sessionFrom(Network.MASTODON, "auth_token=a; ct0=b"))
        photoNetworks.forEach { assertNotNull(signInPage(it)) }
    }

    @Test
    fun thePageCannotOpenOtherAppsAndEndsOnlyAtItsOwnAddress() {
        val done = "multiposter://mastodon?code=a&state=b"
        assertEquals(PageStep.FINISH, pageStep(Network.MASTODON, done, mainFrame = true))
        assertEquals(PageStep.BLOCK, pageStep(Network.MASTODON, done, mainFrame = false))
        assertEquals(PageStep.BLOCK, pageStep(Network.WORDPRESS, done, mainFrame = true))
        assertEquals(PageStep.BLOCK, pageStep(Network.X, "multiposter://x?a=b", mainFrame = true))
        assertEquals(PageStep.BLOCK, pageStep(Network.MASTODON, "multiposter://mastodon.evil?a", mainFrame = true))
        assertEquals(PageStep.OPEN, pageStep(Network.X, "https://x.com/home", mainFrame = true))
        assertEquals(PageStep.OPEN, pageStep(Network.X, "about:blank", mainFrame = false))
        for (url in listOf(
            "http://x.com",
            "intent://x.com#Intent;end",
            "market://details",
            "file:///a",
            "about:blank",
        )) {
            assertEquals(PageStep.BLOCK, pageStep(Network.X, url, mainFrame = true))
        }
    }
}
