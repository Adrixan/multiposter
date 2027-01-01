package org.aufner.multiposter.ui

import androidx.annotation.StringRes
import org.aufner.multiposter.R
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.photoNetworks

/** The page on which a service asks for user name and password, and the cookies that prove a finished sign-in. */
private class WebSignIn(
    val page: String,
    val cookies: Set<String>,
    val marker: String? = null,
)

private val webSignIns =
    mapOf(
        Network.X to WebSignIn("https://x.com/i/flow/login", setOf("auth_token", "ct0")),
        Network.THREADS to WebSignIn("https://www.threads.com/login", setOf("sessionid", "csrftoken")),
        Network.INSTAGRAM to WebSignIn("https://www.instagram.com/accounts/login/", setOf("sessionid", "csrftoken")),
        // Pinterest gives visitors a session cookie too. Only _auth tells the two apart.
        Network.PINTEREST to
            WebSignIn("https://www.pinterest.com/login/", setOf("_pinterest_sess", "csrftoken"), "_auth=1"),
    )

/** Null for services that name their page themselves. */
internal fun signInPage(network: Network): String? = webSignIns[network]?.page

/** Picks the service's own session from the page's [cookies], or null while the user is not signed in. */
internal fun sessionFrom(
    network: Network,
    cookies: String?,
): String? {
    val signIn = webSignIns[network] ?: return null
    val pairs = cookies.orEmpty().split(';').map(String::trim)
    val values =
        signIn.cookies.map { name ->
            val value = pairs.firstOrNull { it.startsWith("$name=") }?.substringAfter('=')
            name to value.orEmpty().removeSurrounding("\"")
        }
    val finished = values.all { it.second.isNotBlank() } && (signIn.marker == null || signIn.marker in pairs)
    return if (finished) values.joinToString("; ") { (name, value) -> "$name=$value" } else null
}

// Instagram can set the session before a security check. Keep its page open until the user
// reaches the feed or the post-login prompt. Cleanup still detects any session via sessionFrom.
internal const val INSTAGRAM_WEB = "https://www.instagram.com"
private const val INSTAGRAM_UPLOAD = "https://i.instagram.com/"

internal fun finishedSession(
    network: Network,
    page: String?,
    cookiesOf: (String) -> String?,
): String? {
    val session = sessionFrom(network, signInPage(network)?.let(cookiesOf))
    if (session == null || network != Network.INSTAGRAM) return session
    val location = page?.substringBefore('?')?.substringBefore('#')?.trimEnd('/')
    return if (location == INSTAGRAM_WEB || location == "$INSTAGRAM_WEB/accounts/onetap") {
        instagramSession(session, cookiesOf("$INSTAGRAM_WEB/"), cookiesOf(INSTAGRAM_UPLOAD))
    } else {
        null
    }
}

// Retain only device cookies the WebView would send to both the upload and publication hosts.
private fun instagramSession(
    session: String,
    web: String?,
    upload: String?,
): String {
    val site = web.orEmpty().split(';').map(String::trim)
    val shared = upload.orEmpty().split(';').map(String::trim)
    val device =
        listOf("mid", "ig_did", "datr").mapNotNull { name ->
            val pair = site.singleOrNull { it.startsWith("$name=") }
            pair?.takeIf { it in shared && it.substringAfter('=').isNotBlank() }
        }
    return (listOf(session) + device).joinToString("; ")
}

/** Why the service's page does not show. */
internal enum class PageProblem(
    @param:StringRes val messageRes: Int,
) {
    OFFLINE(R.string.social_network),
    LIMITED(R.string.page_limited),
    REFUSED(R.string.page_refused),
}

private const val TOO_MANY_REQUESTS = 429

internal fun httpProblem(status: Int): PageProblem =
    if (status == TOO_MANY_REQUESTS) PageProblem.LIMITED else PageProblem.REFUSED

/** Whether the service itself refused a request of its page, so that a button there may do nothing. */
internal fun limitsPage(
    network: Network,
    host: String?,
    status: Int,
): Boolean {
    val site = signInPage(network)?.removePrefix("https://")?.substringBefore('/')?.removePrefix("www.") ?: return false
    return status == TOO_MANY_REQUESTS && (host == site || host.orEmpty().endsWith(".$site"))
}

/**
 * A visit without a sign-in may keep its cookies: the answer to the cookie banner stays valid, and the service does
 * not see a new device at every attempt. A finished sign-in at any service leaves nothing behind for the next account:
 * Threads can sign in through Instagram, so a visit there may hold a session of the other service.
 */
internal fun keepsVisit(
    network: Network,
    cookiesOf: (String) -> String?,
): Boolean {
    val sessions = photoNetworks.mapNotNull { sessionFrom(it, signInPage(it)?.let(cookiesOf)) }
    return signInPage(network) != null && sessions.isEmpty()
}

internal enum class PageStep { OPEN, FINISH, BLOCK }

/** The sign-in page may only lead to encrypted pages, never into other apps, and ends at the app's own address. */
internal fun pageStep(
    network: Network,
    url: String,
    mainFrame: Boolean,
): PageStep {
    val end = "multiposter://${network.name.lowercase()}"
    val scheme = url.substringBefore(':').lowercase()
    return when {
        mainFrame && signInPage(network) == null && (url == end || url.startsWith("$end?")) -> PageStep.FINISH
        scheme == "https" -> PageStep.OPEN
        !mainFrame && scheme in setOf("about", "blob", "data") -> PageStep.OPEN
        else -> PageStep.BLOCK
    }
}

internal fun instagramPage(url: String): Boolean =
    (url.startsWith("$INSTAGRAM_WEB/") || url.startsWith("https://instagram.com/")) && '\\' !in url

/** Session cookies only. Never put a credential in the page URL or inject it with JavaScript. */
internal fun verificationCookie(pair: String): String {
    val privateFlag = if (pair.startsWith("sessionid=")) "; HttpOnly" else ""
    return "$pair; Domain=instagram.com; Path=/; Secure; SameSite=Lax$privateFlag"
}
