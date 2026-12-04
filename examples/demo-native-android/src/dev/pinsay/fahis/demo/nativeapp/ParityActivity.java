package dev.pinsay.fahis.demo.nativeapp;

import android.Manifest;
import android.app.Activity;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.database.Cursor;
import android.graphics.Insets;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.provider.MediaStore;
import android.view.KeyEvent;
import android.view.View;
import android.view.WindowInsets;
import android.view.inputmethod.EditorInfo;
import android.widget.Button;
import android.widget.EditText;
import android.widget.TextView;

/** Screen that exercises matching, digits, the new actions, control flow and swipe-until (T309). */
public class ParityActivity extends Activity {
    private final Handler handler = new Handler(Looper.getMainLooper());
    private TextView lateBanner;
    private TextView counterView;
    private int counter = 0;

    private final Runnable showBanner = new Runnable() {
        @Override
        public void run() {
            lateBanner.setVisibility(View.VISIBLE);
        }
    };

    /** Arabic-Indic digits for a non-negative number. */
    private static String arabicDigits(int n) {
        StringBuilder sb = new StringBuilder();
        for (char c : String.valueOf(n).toCharArray()) {
            sb.append((char) ('٠' + (c - '0')));
        }
        return sb.toString();
    }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        setContentView(R.layout.parity);

        final View scroll = findViewById(R.id.parity_scroll);
        scroll.setOnApplyWindowInsetsListener(new View.OnApplyWindowInsetsListener() {
            @Override
            public WindowInsets onApplyWindowInsets(View v, WindowInsets insets) {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                    Insets bars = insets.getInsets(WindowInsets.Type.systemBars());
                    v.setPadding(bars.left, bars.top, bars.right, bars.bottom);
                } else {
                    v.setPadding(
                            insets.getSystemWindowInsetLeft(),
                            insets.getSystemWindowInsetTop(),
                            insets.getSystemWindowInsetRight(),
                            insets.getSystemWindowInsetBottom());
                }
                return insets;
            }
        });

        Uri data = getIntent().getData();
        TextView link = (TextView) findViewById(R.id.link_params);
        String query = data == null ? null : data.getEncodedQuery();
        link.setText(query == null || query.isEmpty() ? "لا رابط" : query);

        SharedPreferences prefs = getSharedPreferences("parity", MODE_PRIVATE);
        int visits = prefs.getInt("visits", 0) + 1;
        prefs.edit().putInt("visits", visits).apply();
        ((TextView) findViewById(R.id.visits)).setText("الزيارات " + arabicDigits(visits));

        final TextView version = (TextView) findViewById(R.id.version_text);
        findViewById(R.id.toggle_latin).setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                version.setText("الإصدار 1.2");
            }
        });

        final EditText field = (EditText) findViewById(R.id.field);
        final TextView submitted = (TextView) findViewById(R.id.submitted);
        field.setOnEditorActionListener(new TextView.OnEditorActionListener() {
            @Override
            public boolean onEditorAction(TextView v, int actionId, KeyEvent event) {
                boolean enter = event != null && event.getKeyCode() == KeyEvent.KEYCODE_ENTER;
                if (actionId == EditorInfo.IME_ACTION_DONE || enter) {
                    submitted.setText("تم: " + field.getText().toString());
                    return true;
                }
                return false;
            }
        });

        lateBanner = (TextView) findViewById(R.id.late_banner);
        findViewById(R.id.show_later).setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                handler.removeCallbacks(showBanner);
                lateBanner.setVisibility(View.GONE);
                handler.postDelayed(showBanner, 1500L);
            }
        });

        counterView = (TextView) findViewById(R.id.counter);
        findViewById(R.id.inc).setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                counter++;
                counterView.setText("العدد " + arabicDigits(counter));
            }
        });

        findViewById(R.id.open_list).setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                Intent intent = new Intent(ParityActivity.this, ListActivity.class);
                intent.putExtra("arabic", true);
                startActivity(intent);
            }
        });

        final TextView mediaCount = (TextView) findViewById(R.id.media_count);
        ((Button) findViewById(R.id.count_media)).setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                mediaCount.setText(countMedia());
            }
        });
    }

    @Override
    protected void onDestroy() {
        handler.removeCallbacks(showBanner);
        super.onDestroy();
    }

    private String countMedia() {
        String permission = Build.VERSION.SDK_INT >= 33
                ? Manifest.permission.READ_MEDIA_IMAGES
                : Manifest.permission.READ_EXTERNAL_STORAGE;
        if (checkSelfPermission(permission) != PackageManager.PERMISSION_GRANTED) {
            return "صور: بلا إذن";
        }
        try {
            Cursor c = getContentResolver().query(
                    MediaStore.Images.Media.EXTERNAL_CONTENT_URI,
                    new String[] {MediaStore.Images.Media._ID},
                    MediaStore.Images.Media.RELATIVE_PATH + "=?",
                    new String[] {"Pictures/Fahis/"},
                    null);
            int n = 0;
            if (c != null) {
                n = c.getCount();
                c.close();
            }
            return "صور: " + arabicDigits(n);
        } catch (SecurityException e) {
            return "صور: بلا إذن";
        }
    }
}
