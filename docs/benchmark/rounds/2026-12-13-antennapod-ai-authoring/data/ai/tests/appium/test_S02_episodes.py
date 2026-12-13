from conftest import *


def test_S02_podcast_episodes_scroll(app):
    label = app.nav("subscriptions")
    app.wait_title(label)
    app.scroll_to_text("Title 1").click()
    app.scroll_to_text("Feed 2: Item 1")
    app.scroll_to_text("Feed 2: Item 10")
