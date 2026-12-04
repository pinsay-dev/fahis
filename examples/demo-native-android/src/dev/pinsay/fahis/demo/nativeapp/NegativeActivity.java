package dev.pinsay.fahis.demo.nativeapp;

import android.app.Activity;
import android.content.Intent;
import android.graphics.Insets;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.view.View;
import android.view.WindowInsets;
import android.widget.EditText;
import android.widget.TextView;

/** Screen with seeded breaks for the live negative and resilience suite (T314). */
public class NegativeActivity extends Activity {
    private final Handler handler = new Handler(Looper.getMainLooper());
    private TextView slowDone;

    private final Runnable showSlowDone = new Runnable() {
        @Override
        public void run() {
            slowDone.setVisibility(View.VISIBLE);
        }
    };

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        setContentView(R.layout.negative);

        final View scroll = findViewById(R.id.negative_scroll);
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

        final EditText email = (EditText) findViewById(R.id.email);
        final EditText password = (EditText) findViewById(R.id.password);
        final TextView error = (TextView) findViewById(R.id.login_error);
        final TextView welcome = (TextView) findViewById(R.id.welcome);
        slowDone = (TextView) findViewById(R.id.slow_done);

        findViewById(R.id.login).setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                if (email.getText().toString().isEmpty()) {
                    error.setText("البريد مطلوب");
                    error.setVisibility(View.VISIBLE);
                } else if (!"secret".equals(password.getText().toString())) {
                    error.setText("كلمة المرور غير صحيحة");
                    error.setVisibility(View.VISIBLE);
                } else {
                    error.setVisibility(View.GONE);
                    welcome.setVisibility(View.VISIBLE);
                }
            }
        });

        findViewById(R.id.slow).setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                handler.removeCallbacks(showSlowDone);
                handler.postDelayed(showSlowDone, 8000L);
            }
        });

        findViewById(R.id.crash).setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                throw new RuntimeException("fahis demo crash");
            }
        });

        final TextView onTopResult = (TextView) findViewById(R.id.on_top_result);
        findViewById(R.id.on_top).setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                onTopResult.setVisibility(View.VISIBLE);
            }
        });

        findViewById(R.id.go_list).setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                startActivity(new Intent(NegativeActivity.this, ListActivity.class));
            }
        });
    }

    @Override
    protected void onDestroy() {
        handler.removeCallbacks(showSlowDone);
        super.onDestroy();
    }
}
