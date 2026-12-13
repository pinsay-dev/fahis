from conftest import *


def test_S07_search_arabic(app):
    app.by_id("action_search").click()
    app.by_id("search_src_text").send_keys("الحلقة ٢")

    def result_rows():
        sel = 'new UiSelector().text("الحلقة ٢").className("android.widget.TextView")'
        return app.d.find_elements(AppiumBy.ANDROID_UIAUTOMATOR, sel)

    app.wait(lambda: result_rows())
