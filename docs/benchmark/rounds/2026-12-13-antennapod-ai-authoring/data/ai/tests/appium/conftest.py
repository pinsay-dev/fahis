import time
import pytest
from appium import webdriver
from appium.options.android import UiAutomator2Options
from appium.webdriver.common.appiumby import AppiumBy
from selenium.common.exceptions import NoSuchElementException, StaleElementReferenceException
from selenium.webdriver.support.ui import WebDriverWait

PKG = "de.danoeh.antennapod.debug"
CAPS = {
    "platformName": "Android",
    "appium:automationName": "UiAutomator2",
    "appium:udid": "emulator-5582",
    "appium:noReset": True,
    "appium:autoGrantPermissions": False,
    "appium:newCommandTimeout": 120,
}


def _q(s):
    return s.replace("\\", "\\\\").replace('"', '\\"')


class App:
    def __init__(self, d):
        self.d = d

    def rid(self, name):
        return PKG + ":id/" + name

    def find(self, by, val):
        return self.d.find_element(by, val)

    def wait(self, fn, timeout=15):
        return WebDriverWait(
            self.d, timeout, poll_frequency=0.3,
            ignored_exceptions=(NoSuchElementException, StaleElementReferenceException),
        ).until(lambda d: fn())

    def by_id(self, name, timeout=15):
        return self.wait(lambda: self.find(AppiumBy.ID, self.rid(name)), timeout)

    def text_el(self, text, timeout=15):
        sel = 'new UiSelector().text("' + _q(text) + '")'
        return self.wait(lambda: self.find(AppiumBy.ANDROID_UIAUTOMATOR, sel), timeout)

    def visible_text(self, text):
        sel = 'new UiSelector().text("' + _q(text) + '")'
        return len(self.d.find_elements(AppiumBy.ANDROID_UIAUTOMATOR, sel)) > 0

    def scroll_to_text(self, text, max_swipes=10):
        for _ in range(max_swipes):
            if self.visible_text(text):
                return self.text_el(text, 3)
            size = self.d.get_window_size()
            x = size["width"] // 2
            self.d.swipe(x, int(size["height"] * 0.75), x, int(size["height"] * 0.35), 400)
            time.sleep(0.4)
        return self.text_el(text, 3)

    def nav(self, name):
        """Tap bottom nav tab (home/queue/inbox/subscriptions); returns its localized label."""
        el = self.by_id("bottom_navigation_" + name)
        label = el.get_attribute("content-desc")
        el.click()
        return label

    def toolbar_title(self):
        tb = self.by_id("toolbar")
        return tb.find_element(AppiumBy.CLASS_NAME, "android.widget.TextView").text

    def wait_title(self, title):
        self.wait(lambda: self.toolbar_title() == title)


@pytest.fixture
def app():
    opts = UiAutomator2Options().load_capabilities(CAPS)
    d = webdriver.Remote("http://127.0.0.1:4725", options=opts)
    try:
        d.activate_app(PKG)
        a = App(d)
        a.by_id("bottomNavigationView")
        yield a
    finally:
        d.quit()
