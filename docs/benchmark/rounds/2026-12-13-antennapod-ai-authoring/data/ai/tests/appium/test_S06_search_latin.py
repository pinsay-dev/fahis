from conftest import *


def test_S06_search_latin(app):
    app.by_id("action_search").click()
    app.by_id("search_src_text").send_keys("Item 3")
    app.text_el("Feed 1: Item 3")
