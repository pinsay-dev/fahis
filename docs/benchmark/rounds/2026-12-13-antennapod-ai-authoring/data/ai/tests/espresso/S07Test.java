package de.test.antennapod.ai;

import androidx.test.ext.junit.runners.AndroidJUnit4;
import org.junit.Test;
import org.junit.runner.RunWith;

import static de.test.antennapod.ai.AiUtil.*;

@RunWith(AndroidJUnit4.class)
public class S07Test {
    @Test
    public void test() {
        launch();
        search("الحلقة ٢");
        waitText("الحلقة ٢");
    }
}
