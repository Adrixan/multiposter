package org.aufner.multiposter.ui

import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.photoNetworks
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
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
    fun instagramWaitsForTheUserToFinishSecurityChecks() {
        val site = "https://www.instagram.com"
        val session = "sessionid=1%3Ax; csrftoken=c"
        val instagram = Network.INSTAGRAM
        val cookies = { _: String -> "$session; ig_did=device; mid=visit; datr=browser; other=private" }
        for (page in listOf(null, "$site.invalid/", "$site/accounts/login/", "$site/challenge/1/")) {
            assertNull(finishedSession(instagram, page, cookies))
        }
        assertFalse(keepsVisit(instagram, cookies))
        for (page in listOf("$site/?next=home", "$site/accounts/onetap/")) {
            assertEquals("$session; mid=visit; ig_did=device; datr=browser", finishedSession(instagram, page, cookies))
        }
        assertEquals(session, finishedSession(instagram, "$site/") { session })
        val scoped = { url: String -> if (url == "https://i.instagram.com/") "mid=different" else cookies(url) }
        assertEquals(session, finishedSession(instagram, "$site/", scoped))
        assertEquals(session, finishedSession(Network.THREADS, null, cookies))
    }

    @Test
    fun aRefusedPageNamesItsReason() {
        assertEquals(PageProblem.LIMITED, httpProblem(429))
        for (status in listOf(400, 403, 404, 500, 503)) assertEquals(PageProblem.REFUSED, httpProblem(status))
        assertTrue(limitsPage(Network.INSTAGRAM, "www.instagram.com", 429))
        assertTrue(limitsPage(Network.X, "api.x.com", 429))
        assertFalse(limitsPage(Network.INSTAGRAM, "www.instagram.com", 403))
        assertFalse(limitsPage(Network.INSTAGRAM, "static.cdninstagram.com", 429))
        assertFalse(limitsPage(Network.X, "netflix.com", 429))
        assertFalse(limitsPage(Network.X, null, 429))
        assertFalse(limitsPage(Network.MASTODON, "mastodon.social", 429))
    }

    @Test
    fun onlyAVisitWithoutAnyAccountKeepsItsCookies() {
        val visitor = { _: String -> "csrftoken=c; mid=m; guest_id=1" }
        photoNetworks.forEach { assertTrue(keepsVisit(it, visitor)) }
        assertTrue(keepsVisit(Network.INSTAGRAM) { null })
        assertFalse(keepsVisit(Network.MASTODON, visitor))
        val instagram = { url: String -> if ("instagram" in url) "sessionid=1; csrftoken=c" else visitor(url) }
        photoNetworks.forEach { assertFalse(keepsVisit(it, instagram)) }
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

    @Test
    fun verificationStaysOnInstagramAndKeepsCredentialsOutOfScripts() {
        assertTrue(instagramPage("https://www.instagram.com/challenge/1/"))
        assertTrue(instagramPage("https://instagram.com/"))
        assertFalse(instagramPage("https://www.instagram.com.invalid/"))
        assertFalse(instagramPage("https://www.instagram.com@other.invalid/"))
        assertFalse(instagramPage("http://www.instagram.com/"))
        assertFalse(instagramPage("intent://instagram.com/"))
        val header = verificationCookie("sessionid=1%3Aexample")
        assertTrue(header.endsWith("; Secure; SameSite=Lax; HttpOnly"))
        assertFalse(header.contains("Expires"))
        assertFalse(verificationCookie("csrftoken=test").contains("HttpOnly"))
    }
}
