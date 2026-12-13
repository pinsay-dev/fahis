package de.test.antennapod.ai;

import android.content.Intent;
import android.view.View;
import androidx.annotation.StringRes;
import androidx.appcompat.widget.SearchView;
import androidx.recyclerview.widget.RecyclerView;
import androidx.test.espresso.NoMatchingViewException;
import androidx.test.espresso.action.GeneralSwipeAction;
import androidx.test.espresso.action.Press;
import androidx.test.espresso.action.Swipe;
import androidx.test.espresso.ViewInteraction;
import androidx.test.platform.app.InstrumentationRegistry;
import de.danoeh.antennapod.R;
import de.danoeh.antennapod.activity.MainActivity;
import de.test.antennapod.EspressoTestUtils;
import org.hamcrest.Matcher;

import static androidx.test.espresso.Espresso.onView;
import static androidx.test.espresso.action.ViewActions.click;
import static androidx.test.espresso.action.ViewActions.closeSoftKeyboard;
import static androidx.test.espresso.action.ViewActions.replaceText;
import static androidx.test.espresso.assertion.ViewAssertions.matches;
import static androidx.test.espresso.matcher.ViewMatchers.hasDescendant;
import static androidx.test.espresso.matcher.ViewMatchers.isAssignableFrom;
import static androidx.test.espresso.matcher.ViewMatchers.isDescendantOfA;
import static androidx.test.espresso.matcher.ViewMatchers.isDisplayed;
import static androidx.test.espresso.matcher.ViewMatchers.isRoot;
import static androidx.test.espresso.matcher.ViewMatchers.withId;
import static androidx.test.espresso.matcher.ViewMatchers.withText;
import static org.hamcrest.Matchers.allOf;
import static org.hamcrest.Matchers.instanceOf;
import static org.hamcrest.Matchers.not;

public class AiUtil {
    static final long WAIT = 10000;

    static void launch() {
        Intent i = new Intent(InstrumentationRegistry.getInstrumentation().getTargetContext(), MainActivity.class);
        i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        InstrumentationRegistry.getInstrumentation().startActivitySync(i);
        InstrumentationRegistry.getInstrumentation().waitForIdleSync();
    }

    static Matcher<View> shown(Matcher<View> m) {
        return allOf(m, isDisplayed());
    }

    static Matcher<View> text(String s) {
        return shown(withText(s));
    }

    static void waitText(String s) {
        EspressoTestUtils.waitForViewGlobally(text(s), WAIT);
    }

    static void clickText(String s) {
        waitText(s);
        onView(text(s)).perform(click());
    }

    static void scrollToText(String s) {
        for (int i = 0; i < 15; i++) {
            try {
                onView(text(s)).check(matches(isDisplayed()));
                return;
            } catch (NoMatchingViewException | AssertionError e) {
                onView(isRoot()).perform(new GeneralSwipeAction(Swipe.SLOW,
                        view -> new float[] {view.getWidth() / 2f, view.getHeight() * 0.65f},
                        view -> new float[] {view.getWidth() / 2f, view.getHeight() * 0.3f},
                        Press.FINGER));
            }
        }
    }

    static Matcher<View> title(@StringRes int res) {
        return shown(allOf(withText(res), not(isDescendantOfA(withId(R.id.bottomNavigationView)))));
    }

    static void waitTitle(@StringRes int res) {
        EspressoTestUtils.waitForViewGlobally(title(res), WAIT);
    }

    static void bottomNav(@StringRes int res) {
        EspressoTestUtils.waitForViewGlobally(allOf(withText(res),
                isDescendantOfA(withId(R.id.bottomNavigationView)), isDisplayed()), WAIT);
        EspressoTestUtils.clickBottomNavItem(res);
    }

    static void openSubscriptions() {
        bottomNav(R.string.subscriptions_label);
        waitTitle(R.string.subscriptions_label);
    }

    static void search(String query) {
        EspressoTestUtils.waitForViewGlobally(shown(withId(R.id.action_search)), WAIT);
        onView(shown(withId(R.id.action_search))).perform(click());
        Matcher<View> field = shown(instanceOf(SearchView.SearchAutoComplete.class));
        EspressoTestUtils.waitForViewGlobally(field, WAIT);
        ViewInteraction v = onView(field);
        v.perform(replaceText(query), closeSoftKeyboard());
    }
}
