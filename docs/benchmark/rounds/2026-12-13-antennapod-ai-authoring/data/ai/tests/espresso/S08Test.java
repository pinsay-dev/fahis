package de.test.antennapod.ai;

import androidx.test.ext.junit.runners.AndroidJUnit4;
import de.danoeh.antennapod.R;
import org.junit.Test;
import org.junit.runner.RunWith;

import static androidx.test.espresso.Espresso.onView;
import static androidx.test.espresso.assertion.ViewAssertions.doesNotExist;
import static androidx.test.espresso.matcher.ViewMatchers.withText;
import static de.test.antennapod.ai.AiUtil.*;

@RunWith(AndroidJUnit4.class)
public class S08Test {
    @Test
    public void test() {
        launch();
        search("zzqx");
        EspressoTestUtils_wait();
        onView(withText("Feed 1: Item 3")).check(doesNotExist());
    }

    private void EspressoTestUtils_wait() {
        de.test.antennapod.EspressoTestUtils.waitForViewGlobally(
                shown(withText(R.string.search_online)), WAIT);
    }
}
