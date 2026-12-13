package de.test.antennapod.ai;

import androidx.test.ext.junit.runners.AndroidJUnit4;
import org.junit.Test;
import org.junit.runner.RunWith;

import static de.test.antennapod.ai.AiUtil.*;

@RunWith(AndroidJUnit4.class)
public class S01Test {
    @Test
    public void test() {
        launch();
        openSubscriptions();
        String[] titles = {"Title 0", "Title 1", "Title 2", "Title 3", "Title 4", "بُودكاست الأخبار", "مقابلات تقنية"};
        for (String t : titles) {
            scrollToText(t);
            waitText(t);
        }
    }
}
