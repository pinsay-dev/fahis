package dev.pinsay.fahis.demo.nativeapp;

import android.app.Activity;
import android.content.Intent;
import android.graphics.Color;
import android.graphics.Insets;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.text.Editable;
import android.text.InputType;
import android.text.TextWatcher;
import android.util.TypedValue;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowInsets;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;

public class MainActivity extends Activity {
    private boolean isArabic = true;
    private boolean hasError = false;
    private boolean isDelayedReady = false;
    private boolean isDelayPending = false;

    private LinearLayout root;
    private TextView titleView;
    private Button langToggleButton;
    private EditText userInput;
    private EditText passwordInput;
    private Button loginButton;
    private TextView echoView;
    private TextView errorView;
    private TextView mixedView;
    private Button delayStartButton;
    private TextView delayedView;
    private Button openListButton;
    private Button openWebButton;
    private Button openParityButton;
    private Button openNegativeButton;

    private final Handler handler = new Handler(Looper.getMainLooper());
    private final Runnable delayRunnable = new Runnable() {
        @Override
        public void run() {
            isDelayPending = false;
            isDelayedReady = true;
            delayedView.setText(isArabic ? "جاهز" : "Ready");
        }
    };

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);

        final int basePad = dp(16);

        root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        root.setPadding(basePad, basePad, basePad, basePad);
        root.setLayoutParams(new ViewGroup.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT,
                ViewGroup.LayoutParams.MATCH_PARENT));

        root.setOnApplyWindowInsetsListener(new View.OnApplyWindowInsetsListener() {
            @Override
            public WindowInsets onApplyWindowInsets(View v, WindowInsets insets) {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                    Insets bars = insets.getInsets(WindowInsets.Type.systemBars());
                    v.setPadding(
                            basePad + bars.left,
                            basePad + bars.top,
                            basePad + bars.right,
                            basePad + bars.bottom);
                } else {
                    v.setPadding(
                            basePad + insets.getSystemWindowInsetLeft(),
                            basePad + insets.getSystemWindowInsetTop(),
                            basePad + insets.getSystemWindowInsetRight(),
                            basePad + insets.getSystemWindowInsetBottom());
                }
                return insets;
            }
        });

        LinearLayout.LayoutParams fullWidth = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT,
                ViewGroup.LayoutParams.WRAP_CONTENT);
        fullWidth.bottomMargin = dp(6);

        titleView = new TextView(this);
        titleView.setId(R.id.title);
        titleView.setTextSize(TypedValue.COMPLEX_UNIT_SP, 22);
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            titleView.setAccessibilityHeading(true);
        }
        root.addView(titleView, new LinearLayout.LayoutParams(fullWidth));

        TextView launchArgsView = new TextView(this);
        launchArgsView.setId(R.id.launch_args);
        Intent launchIntent = getIntent();
        if (launchIntent != null && (launchIntent.hasExtra("fahis_text") || launchIntent.hasExtra("fahis_count")
                || launchIntent.hasExtra("fahis_big") || launchIntent.hasExtra("fahis.flag")
                || launchIntent.hasExtra("fahis_token"))) {
            String text = launchIntent.getStringExtra("fahis_text");
            String token = launchIntent.getStringExtra("fahis_token");
            launchArgsView.setText("text=" + (text == null ? "-" : text)
                    + " count=" + launchIntent.getIntExtra("fahis_count", -1)
                    + " big=" + launchIntent.getLongExtra("fahis_big", -1L)
                    + " flag=" + launchIntent.getBooleanExtra("fahis.flag", false)
                    + " token=" + (token == null || token.isEmpty() ? "none" : "set"));
        } else {
            launchArgsView.setVisibility(View.GONE);
        }
        root.addView(launchArgsView, new LinearLayout.LayoutParams(fullWidth));

        langToggleButton = new Button(this);
        langToggleButton.setId(R.id.lang_toggle);
        langToggleButton.setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                isArabic = !isArabic;
                renderTexts();
            }
        });
        root.addView(langToggleButton, new LinearLayout.LayoutParams(fullWidth));

        userInput = new EditText(this);
        userInput.setId(R.id.user);
        userInput.setInputType(InputType.TYPE_CLASS_TEXT);
        userInput.setSingleLine(true);
        userInput.addTextChangedListener(new TextWatcher() {
            @Override
            public void beforeTextChanged(CharSequence s, int start, int count, int after) {
            }

            @Override
            public void onTextChanged(CharSequence s, int start, int before, int count) {
                echoView.setText(s.toString());
            }

            @Override
            public void afterTextChanged(Editable s) {
            }
        });
        root.addView(userInput, new LinearLayout.LayoutParams(fullWidth));

        passwordInput = new EditText(this);
        passwordInput.setId(R.id.password);
        passwordInput.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_PASSWORD);
        root.addView(passwordInput, new LinearLayout.LayoutParams(fullWidth));

        loginButton = new Button(this);
        loginButton.setId(R.id.login);
        loginButton.setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                String current = userInput.getText().toString().trim();
                if (current.isEmpty()) {
                    hasError = true;
                    errorView.setText(isArabic ? "اسم المستخدم مطلوب" : "User name is required");
                } else {
                    hasError = false;
                    errorView.setText("");
                }
            }
        });
        root.addView(loginButton, new LinearLayout.LayoutParams(fullWidth));

        echoView = new TextView(this);
        echoView.setId(R.id.echo);
        echoView.setText("");
        root.addView(echoView, new LinearLayout.LayoutParams(fullWidth));

        errorView = new TextView(this);
        errorView.setId(R.id.error);
        errorView.setTextColor(Color.RED);
        errorView.setText("");
        root.addView(errorView, new LinearLayout.LayoutParams(fullWidth));

        mixedView = new TextView(this);
        mixedView.setId(R.id.mixed);
        mixedView.setText("رقم الطلب: ORD-2026-42");
        root.addView(mixedView, new LinearLayout.LayoutParams(fullWidth));

        delayStartButton = new Button(this);
        delayStartButton.setId(R.id.delay_start);
        delayStartButton.setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                handler.removeCallbacks(delayRunnable);
                isDelayedReady = false;
                isDelayPending = true;
                delayedView.setText(isArabic ? "انتظار" : "Waiting");
                handler.postDelayed(delayRunnable, 2000L);
            }
        });
        root.addView(delayStartButton, new LinearLayout.LayoutParams(fullWidth));

        delayedView = new TextView(this);
        delayedView.setId(R.id.delayed);
        delayedView.setText("");
        root.addView(delayedView, new LinearLayout.LayoutParams(fullWidth));

        openListButton = new Button(this);
        openListButton.setId(R.id.open_list);
        openListButton.setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                Intent intent = new Intent(MainActivity.this, ListActivity.class);
                intent.putExtra("arabic", isArabic);
                startActivity(intent);
            }
        });
        root.addView(openListButton, new LinearLayout.LayoutParams(fullWidth));

        openWebButton = new Button(this);
        openWebButton.setId(R.id.open_web);
        openWebButton.setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                startActivity(new Intent(MainActivity.this, WebActivity.class));
            }
        });
        root.addView(openWebButton, new LinearLayout.LayoutParams(fullWidth));

        openParityButton = new Button(this);
        openParityButton.setId(R.id.open_parity);
        openParityButton.setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                startActivity(new Intent(MainActivity.this, ParityActivity.class));
            }
        });
        root.addView(openParityButton, new LinearLayout.LayoutParams(fullWidth));

        openNegativeButton = new Button(this);
        openNegativeButton.setId(R.id.open_negative);
        openNegativeButton.setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                startActivity(new Intent(MainActivity.this, NegativeActivity.class));
            }
        });
        root.addView(openNegativeButton, new LinearLayout.LayoutParams(fullWidth));

        setContentView(root);
        renderTexts();
    }

    @Override
    protected void onDestroy() {
        handler.removeCallbacks(delayRunnable);
        super.onDestroy();
    }

    private void renderTexts() {
        root.setLayoutDirection(isArabic ? View.LAYOUT_DIRECTION_RTL : View.LAYOUT_DIRECTION_LTR);
        titleView.setText(isArabic ? "تسجيل الدخول" : "Sign in");
        langToggleButton.setText(isArabic ? "English" : "العربية");
        userInput.setHint(isArabic ? "اسم المستخدم" : "User name");
        passwordInput.setHint(isArabic ? "كلمة المرور" : "Password");
        loginButton.setText(isArabic ? "دخول" : "Log in");
        delayStartButton.setText(isArabic ? "بدء التأخير" : "Start delay");
        openListButton.setText(isArabic ? "فتح القائمة" : "Open list");
        openWebButton.setText(isArabic ? "فتح الويب" : "Open web");
        openParityButton.setText(isArabic ? "فتح شاشة التكافؤ" : "Open parity");
        openNegativeButton.setText(isArabic ? "فتح شاشة السلبي" : "Open negative");

        if (hasError) {
            errorView.setText(isArabic ? "اسم المستخدم مطلوب" : "User name is required");
        } else {
            errorView.setText("");
        }

        if (isDelayedReady) {
            delayedView.setText(isArabic ? "جاهز" : "Ready");
        } else if (isDelayPending) {
            delayedView.setText(isArabic ? "انتظار" : "Waiting");
        }
    }

    private int dp(int value) {
        return Math.round(TypedValue.applyDimension(
                TypedValue.COMPLEX_UNIT_DIP,
                value,
                getResources().getDisplayMetrics()));
    }
}
