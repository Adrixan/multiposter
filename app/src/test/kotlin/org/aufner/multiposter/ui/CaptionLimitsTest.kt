package org.aufner.multiposter.ui

import org.aufner.multiposter.domain.Network
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class CaptionLimitsTest {
    private val blue = setOf(Network.BLUESKY)
    private val family = "👩‍👩‍👦‍👦"
    private val combined = "o\u0308"

    @Test
    fun blueskyEnforcesBothIndependentBoundaries() {
        val chars = combined.repeat(299) + family
        assertTrue(captionErrors(chars, blue, 500).isEmpty())
        assertEquals(CaptionOverflow(Network.BLUESKY, 301, 300), captionErrors(chars + "!", blue, 500).single())
        val bytes = family.repeat(120)
        assertEquals(3000, bytes.toByteArray().size)
        assertTrue(captionErrors(bytes, blue, 500).isEmpty())
        val excess = CaptionOverflow(Network.BLUESKY, 3001, 3000, bytes = true)
        assertEquals(excess, captionErrors(bytes + "a", blue, 500).single())
        assertEquals(2, captionErrors(family.repeat(301), blue, 500).size)
    }

    @Test
    fun mastodonUsesTheAccountLimitWithLinksAndPunctuation() {
        val caption = family + combined + " http://a.at https://example.org/longer/path/with_(brackets)."
        assertEquals(51, mastodonLength(caption))
        assertEquals(25, mastodonLength("(HTTPS://example.org)"))
        val mastodon = setOf(Network.MASTODON)
        assertTrue(captionErrors(caption, mastodon, 51).isEmpty())
        assertEquals(CaptionOverflow(Network.MASTODON, 51, 50), captionErrors(caption, mastodon, 50).single())
    }

    @Test
    fun mastodonCountsTextAroundLinksOutsideTheLink() {
        assertEquals(8, mastodonLength("https://"))
        assertEquals(11, mastodonLength("https://..."))
        assertEquals(25, mastodonLength("[https://example.org/a]"))
        assertEquals(25, mastodonLength("'https://example.org/a'"))
        assertEquals(26, mastodonLength("(https://example.org/a.)"))
        assertEquals(23, mastodonLength("https://example.org/a_(b)"))
    }

    @Test
    fun discordCountsUnicodeCodePointsAndOnlySelectedNetworksMatter() {
        val discord = setOf(Network.DISCORD)
        val exact = "😀".repeat(2000)
        assertTrue(captionErrors(exact, discord, 500).isEmpty())
        assertEquals(2001, captionErrors(exact + "!", discord, 500).single().count)
        assertTrue(captionErrors(exact, setOf(Network.TELEGRAM, Network.WHATSAPP), 500).isEmpty())
    }
}
