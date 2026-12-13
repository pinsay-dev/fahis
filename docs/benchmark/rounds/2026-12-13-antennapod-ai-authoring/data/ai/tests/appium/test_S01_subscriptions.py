from conftest import *

TITLES = ["Title %d" % i for i in range(5)] + ["بُودكاست الأخبار", "مقابلات تقنية"]


def test_S01_subscriptions(app):
    label = app.nav("subscriptions")
    app.wait_title(label)
    for t in TITLES:
        app.scroll_to_text(t)
