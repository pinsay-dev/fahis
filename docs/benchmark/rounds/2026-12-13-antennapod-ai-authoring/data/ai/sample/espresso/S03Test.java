package de.test.antennapod.ai;

import androidx.test.ext.junit.runners.AndroidJUnit4;
import org.junit.Test;
import org.junit.runner.RunWith;

import static de.test.antennapod.ai.AiUtil.*;

@RunWith(AndroidJUnit4.class)
public class S03Test {
    @Test
    public void test() {
        launch();
        openSubscriptions();
        scrollToText("بُودكاست الأخبار");
        clickText("بُودكاست الأخبار");
        waitText("إذاعة الصباح");
        waitText("الحلقة ١");
    }
}
