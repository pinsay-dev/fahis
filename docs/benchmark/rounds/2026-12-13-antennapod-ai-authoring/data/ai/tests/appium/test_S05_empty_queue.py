from conftest import *


def test_S05_empty_queue(app):
    label = app.nav("queue")
    app.wait_title(label)
    el = app.by_id("emptyViewTitle")
    assert el.text.strip()
    assert el.is_displayed()
