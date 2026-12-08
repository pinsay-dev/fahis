## Score per mode (last row of a case and mode counts)

| mode | correct accepts | correct rejects | total | infra |
|---|---|---|---|---|
| espresso | 7/26 | 13/13 | 20/39 | 0 |
| fahis | 26/26 | 13/13 | 39/39 | 0 |
| maestro | 7/26 | 13/13 | 20/39 | 0 |
| maestro-regex | 26/26 | 13/13 | 39/39 | 0 |
| appium | 7/26 | 13/13 | 20/39 | 0 |
| appium-regex | 26/26 | 13/13 | 39/39 | 0 |

appium-regex uses the same hand-written regular expressions as maestro-regex (bench/arabic/tolerant_regex.py, written for the measured round), passed to UiSelector().textMatches; no new authoring.

## Form by mode (correct / cases)

| form | espresso | fahis | maestro | maestro-regex | appium | appium-regex |
|---|---|---|---|---|---|---|
| exact | 7/7 | 7/7 | 7/7 | 7/7 | 7/7 | 7/7 |
| diacritics | 0/6 | 6/6 | 0/6 | 6/6 | 0/6 | 6/6 |
| alef | 0/4 | 4/4 | 0/4 | 4/4 | 0/4 | 4/4 |
| teh-heh | 0/2 | 2/2 | 0/2 | 2/2 | 0/2 | 2/2 |
| tatweel | 0/6 | 6/6 | 0/6 | 6/6 | 0/6 | 6/6 |
| digits | 0/1 | 1/1 | 0/1 | 1/1 | 0/1 | 1/1 |
| reject-letter | 6/6 | 6/6 | 6/6 | 6/6 | 6/6 | 6/6 |
| reject-word | 6/6 | 6/6 | 6/6 | 6/6 | 6/6 | 6/6 |
| reject-number | 1/1 | 1/1 | 1/1 | 1/1 | 1/1 | 1/1 |

## False verdicts by case (fail_msg: first 120 chars)

| mode | case_id | verdict | fail_msg |
|---|---|---|---|
| espresso | N-digits | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W1-diacritics | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W1-tatweel | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W1-teh-heh | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W2-alef | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: (an instance of android.widget.Tex |
| espresso | W2-diacritics | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: (an instance of android.widget.Tex |
| espresso | W2-tatweel | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: (an instance of android.widget.Tex |
| espresso | W2-teh-heh | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: (an instance of android.widget.Tex |
| espresso | W3-alef | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W3-diacritics | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W3-tatweel | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W4-alef | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W4-diacritics | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W4-tatweel | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W5-diacritics | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: (an instance of android.widget.Tex |
| espresso | W5-tatweel | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: (an instance of android.widget.Tex |
| espresso | W6-alef | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W6-diacritics | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W6-tatweel | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| maestro | N-digits | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W1-diacritics | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W1-tatweel | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W1-teh-heh | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W2-alef | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W2-diacritics | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W2-tatweel | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W2-teh-heh | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W3-alef | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W3-diacritics | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W3-tatweel | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W4-alef | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W4-diacritics | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W4-tatweel | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W5-diacritics | false-reject | Assert that "${S_bench_expected}", Child of: id: toolbar is visible... FAILED |
| maestro | W5-tatweel | false-reject | Assert that "${S_bench_expected}", Child of: id: toolbar is visible... FAILED |
| maestro | W6-alef | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W6-diacritics | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W6-tatweel | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| appium | N-digits | false-reject | AssertionError: no element matching '٣.١٣.٠-beta١ (٠٨d٥fba٢٩)' |
| appium | W1-diacritics | false-reject | AssertionError: no element matching 'سِيَاسَةُ الخُصُوصِيَّةِ' |
| appium | W1-tatweel | false-reject | AssertionError: no element matching 'سيـاسة الخصـوصية' |
| appium | W1-teh-heh | false-reject | AssertionError: no element matching 'سياسه الخصوصيه' |
| appium | W2-alef | false-reject | AssertionError: no element matching 'اضافة مسموعية' |
| appium | W2-diacritics | false-reject | AssertionError: no element matching 'إِضَافَةُ مَسْمُوعِيَّةٍ' |
| appium | W2-tatweel | false-reject | AssertionError: no element matching 'إضـافة مسمـوعية' |
| appium | W2-teh-heh | false-reject | AssertionError: no element matching 'إضافه مسموعيه' |
| appium | W3-alef | false-reject | AssertionError: no element matching 'اَقفِل الطابور' |
| appium | W3-diacritics | false-reject | AssertionError: no element matching 'أقفل الطابور' |
| appium | W3-tatweel | false-reject | AssertionError: no element matching 'أَقفِل الطـابور' |
| appium | W4-alef | false-reject | AssertionError: no element matching 'احذف بعد انتهاء التشغيل' |
| appium | W4-diacritics | false-reject | AssertionError: no element matching 'اِحْذِفْ بَعْدَ إِنْتِهَاءِ التَّشْغِيلِ' |
| appium | W4-tatweel | false-reject | AssertionError: no element matching 'احذف بعد إنتهـاء التشغيـل' |
| appium | W5-diacritics | false-reject | AssertionError: no element matching 'الطَّابُورُ' |
| appium | W5-tatweel | false-reject | AssertionError: no element matching 'الطـابور' |
| appium | W6-alef | false-reject | AssertionError: no element matching 'الغاء' |
| appium | W6-diacritics | false-reject | AssertionError: no element matching 'إِلْغَاء' |
| appium | W6-tatweel | false-reject | AssertionError: no element matching 'إلغـاء' |
