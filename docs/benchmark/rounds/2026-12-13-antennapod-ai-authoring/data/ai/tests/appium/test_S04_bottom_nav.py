from conftest import *


def test_S04_bottom_navigation(app):
    for name in ["queue", "inbox", "subscriptions", "home"]:
        label = app.nav(name)
        assert label
        app.wait_title(label)
