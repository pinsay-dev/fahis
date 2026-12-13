from conftest import *


def test_S08_search_no_results(app):
    app.by_id("action_search").click()
    app.by_id("search_src_text").send_keys("zzqx")
    btn = app.by_id("actionButton")
    assert btn.is_displayed() and btn.text.strip()
    # no episode or podcast rows
    assert not app.d.find_elements(AppiumBy.ID, app.rid("titleLabel"))
    assert not app.d.find_elements(AppiumBy.ID, app.rid("txtvTitle"))
