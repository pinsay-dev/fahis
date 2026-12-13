from conftest import *


def test_S03_arabic_podcast(app):
    label = app.nav("subscriptions")
    app.wait_title(label)
    app.scroll_to_text("بُودكاست الأخبار").click()
    app.text_el("إذاعة الصباح")
    app.scroll_to_text("الحلقة ١")
