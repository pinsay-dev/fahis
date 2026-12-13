package de.test.antennapod.ai;

import androidx.test.ext.junit.runners.AndroidJUnit4;
import de.danoeh.antennapod.R;
import org.junit.Test;
import org.junit.runner.RunWith;

import static de.test.antennapod.ai.AiUtil.*;

@RunWith(AndroidJUnit4.class)
public class S05Test {
    @Test
    public void test() {
        launch();
        bottomNav(R.string.queue_label);
        waitTitle(R.string.no_items_header_label);
    }
}
