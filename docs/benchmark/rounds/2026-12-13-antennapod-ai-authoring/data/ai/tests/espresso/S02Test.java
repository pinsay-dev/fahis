package de.test.antennapod.ai;

import androidx.test.ext.junit.runners.AndroidJUnit4;
import org.junit.Test;
import org.junit.runner.RunWith;

import static de.test.antennapod.ai.AiUtil.*;

@RunWith(AndroidJUnit4.class)
public class S02Test {
    @Test
    public void test() {
        launch();
        openSubscriptions();
        clickText("Title 1");
        waitText("Feed 2: Item 1");
        scrollToText("Feed 2: Item 10");
        waitText("Feed 2: Item 10");
    }
}
