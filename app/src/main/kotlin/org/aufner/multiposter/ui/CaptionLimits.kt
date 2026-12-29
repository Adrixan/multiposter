package org.aufner.multiposter.ui

import org.aufner.multiposter.domain.Network

private const val X_LIMIT = 280
private const val SHORT_CAPTION = 500
private const val INSTAGRAM_CHARACTERS = 2200
private const val BLUESKY_CHARACTERS = 300
private const val BLUESKY_BYTES = 3000
private const val DISCORD_CHARACTERS = 2000
private const val DEFAULT_MASTODON_LIMIT = 500
private const val LINK_LENGTH = 23
private const val LINK_TAIL = ".,!?;:…*'‘’“”«»]}|"
private val grapheme = Regex("""\X""")
private val link = Regex("""(?i)\bhttps?://[^\s<>"\p{Z}]+""")

internal data class CaptionOverflow(
    val network: Network,
    val count: Int,
    val limit: Int,
    val bytes: Boolean = false,
)

internal fun mastodonLength(text: String): Int {
    val normalized =
        link.replace(text) { match ->
            val url = trimLink(match.value)
            if (url.endsWith("://")) match.value else "x".repeat(LINK_LENGTH) + match.value.drop(url.length)
        }
    return grapheme.findAll(normalized).count()
}

/** Drops sentence punctuation and closing brackets that belong to the text around the link. */
private fun trimLink(raw: String): String {
    var url = raw
    do {
        val before = url
        url = url.trimEnd { it in LINK_TAIL }
        if (url.endsWith(')') && url.count { it == ')' } > url.count { it == '(' }) url = url.dropLast(1)
    } while (url != before)
    return url
}

internal fun ComposeUiState.captionErrors(): List<CaptionOverflow> {
    val selected = targets.filter { it.selected }.map { it.target.network }.toSet()
    val serverLimit = messengers.firstOrNull { it.network == Network.MASTODON }?.captionLimit
    return captionErrors(caption, selected, serverLimit ?: DEFAULT_MASTODON_LIMIT)
}

internal fun captionErrors(
    text: String,
    networks: Set<Network>,
    mastodonLimit: Int,
): List<CaptionOverflow> =
    buildList<CaptionOverflow> {
        for (network in networks) {
            when (network) {
                Network.TELEGRAM, Network.WHATSAPP, Network.SIGNAL, Network.WORDPRESS -> {
                    continue
                }

                Network.BLUESKY -> {
                    add(CaptionOverflow(network, grapheme.findAll(text).count(), BLUESKY_CHARACTERS))
                    add(CaptionOverflow(network, text.toByteArray().size, BLUESKY_BYTES, bytes = true))
                }

                Network.MASTODON -> {
                    add(CaptionOverflow(network, mastodonLength(text), mastodonLimit))
                }

                Network.THREADS, Network.PINTEREST -> {
                    add(CaptionOverflow(network, text.codePointCount(0, text.length), SHORT_CAPTION))
                }

                Network.X -> {
                    add(CaptionOverflow(network, xLength(text), X_LIMIT))
                }

                Network.INSTAGRAM -> {
                    add(CaptionOverflow(network, text.codePointCount(0, text.length), INSTAGRAM_CHARACTERS))
                }

                Network.DISCORD -> {
                    add(CaptionOverflow(network, text.codePointCount(0, text.length), DISCORD_CHARACTERS))
                }
            }
        }
    }.filter { it.count > it.limit }

// Keep the approximation in sync with gocore/unofficial/x.go.
private val singleWeight = listOf(0..0x10ff, 0x2000..0x200d, 0x2010..0x201f, 0x2032..0x2037)

internal fun xLength(text: String): Int {
    val normalized =
        link.replace(text) { match ->
            "x".repeat(LINK_LENGTH) + match.value.takeLastWhile { it in LINK_TAIL }
        }
    return normalized
        .codePoints()
        .map { code -> if (singleWeight.any { code in it }) 1 else 2 }
        .sum()
}
