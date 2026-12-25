package app.pinky.companion

/**
 * Keeps a finger off the buttons of a card that has just come up over the
 * app the person is touching, or has taken the place of another: that touch
 * was meant for what was there before. Desktop Pinky waits as long
 * (clickGuard in ui/panel.go).
 */
object TouchGuard {
    const val MS = 500L

    /** Whether a finger put down at now comes too soon after the card came up. Both are uptimes. */
    fun tooSoon(shownAt: Long, now: Long): Boolean = now - shownAt < MS
}
