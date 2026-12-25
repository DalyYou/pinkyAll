package app.pinky.companion

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class TouchGuardTest {

    @Test
    fun aCardTakesNoTouchForHalfASecond() {
        assertTrue(TouchGuard.tooSoon(shownAt = 10_000, now = 10_000))
        assertTrue(TouchGuard.tooSoon(shownAt = 10_000, now = 10_499))
        assertFalse(TouchGuard.tooSoon(shownAt = 10_000, now = 10_500))
    }

    @Test
    fun aFingerDownBeforeTheCardIsTooSoon() {
        assertTrue(TouchGuard.tooSoon(shownAt = 10_000, now = 9_900))
    }
}
