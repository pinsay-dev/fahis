import 'package:demo/main.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';

void main() {
  testWidgets('home screen exposes all expected semantics identifiers', (
    WidgetTester tester,
  ) async {
    await tester.pumpWidget(const FahisDemoApp());

    for (final String id in const [
      'home-root',
      'home-title',
      'lang-toggle',
      'nav-login',
      'nav-list',
      'nav-delayed',
      'nav-unicode',
      'nav-cards',
      'nav-settings',
    ]) {
      expect(find.bySemanticsIdentifier(id), findsOneWidget);
    }
  });

  testWidgets('login screen validates empty username and succeeds on input', (
    WidgetTester tester,
  ) async {
    await tester.pumpWidget(const FahisDemoApp());

    await tester.tap(find.bySemanticsIdentifier('nav-login'));
    await tester.pumpAndSettle();

    expect(find.bySemanticsIdentifier('login-form'), findsOneWidget);
    expect(find.bySemanticsIdentifier('user-name'), findsOneWidget);
    expect(find.bySemanticsIdentifier('password'), findsOneWidget);
    expect(find.bySemanticsIdentifier('login-submit'), findsOneWidget);

    await tester.tap(find.bySemanticsIdentifier('login-submit'));
    await tester.pump();

    expect(find.bySemanticsIdentifier('login-error'), findsOneWidget);
    expect(find.text('اسم المستخدم مطلوب'), findsOneWidget);

    await tester.enterText(
      find.bySemanticsIdentifier('user-name'),
      'fahis-user',
    );
    await tester.tap(find.bySemanticsIdentifier('login-submit'));
    await tester.pumpAndSettle();

    expect(find.bySemanticsIdentifier('home-title'), findsOneWidget);
    expect(find.text('مرحبًا'), findsOneWidget);
  });

  testWidgets('list, delayed, unicode, cards, and settings expose all IDs', (
    WidgetTester tester,
  ) async {
    await tester.pumpWidget(const FahisDemoApp());

    // Long List screen
    await tester.tap(find.bySemanticsIdentifier('nav-list'));
    await tester.pumpAndSettle();
    expect(find.bySemanticsIdentifier('long-list'), findsOneWidget);
    expect(find.bySemanticsIdentifier('item-1'), findsOneWidget);
    expect(find.text('عنصر 1'), findsOneWidget);
    await tester.pageBack();
    await tester.pumpAndSettle();

    // Delayed screen
    await tester.tap(find.bySemanticsIdentifier('nav-delayed'));
    await tester.pumpAndSettle();
    expect(find.bySemanticsIdentifier('delay-start'), findsOneWidget);
    expect(find.bySemanticsIdentifier('delay-status'), findsOneWidget);
    await tester.tap(find.bySemanticsIdentifier('delay-start'));
    await tester.pump(const Duration(seconds: 2));
    expect(find.text('جاهز'), findsOneWidget);
    await tester.pageBack();
    await tester.pumpAndSettle();

    // Unicode screen
    await tester.tap(find.bySemanticsIdentifier('nav-unicode'));
    await tester.pumpAndSettle();
    expect(find.bySemanticsIdentifier('unicode-input'), findsOneWidget);
    expect(find.bySemanticsIdentifier('unicode-echo'), findsOneWidget);
    expect(find.bySemanticsIdentifier('mixed-text'), findsOneWidget);
    expect(find.bySemanticsIdentifier('bidi-text'), findsOneWidget);
    expect(find.text('رقم الطلب: ORD-2026-42'), findsOneWidget);
    expect(find.text('\u200Fمرحبا'), findsOneWidget);

    const String arabicSample = 'اختبار فاحص العربي';
    await tester.enterText(
      find.bySemanticsIdentifier('unicode-input'),
      arabicSample,
    );
    await tester.pump();
    expect(
      find.descendant(
        of: find.bySemanticsIdentifier('unicode-echo'),
        matching: find.text(arabicSample),
      ),
      findsOneWidget,
    );
    await tester.pageBack();
    await tester.pumpAndSettle();

    // Cards screen
    await tester.tap(find.bySemanticsIdentifier('nav-cards'));
    await tester.pumpAndSettle();
    expect(find.bySemanticsIdentifier('card-selected'), findsOneWidget);
    for (int i = 1; i <= 6; i++) {
      expect(find.bySemanticsIdentifier('card-$i'), findsOneWidget);
    }
    await tester.tap(find.bySemanticsIdentifier('card-3'));
    await tester.pump();
    expect(
      find.descendant(
        of: find.bySemanticsIdentifier('card-selected'),
        matching: find.text('card-3'),
      ),
      findsOneWidget,
    );
    await tester.pageBack();
    await tester.pumpAndSettle();

    // Settings screen
    await tester.tap(find.bySemanticsIdentifier('nav-settings'));
    await tester.pumpAndSettle();
    expect(find.bySemanticsIdentifier('toggle-ids'), findsOneWidget);
    expect(find.bySemanticsIdentifier('toggle-rtl-defect'), findsOneWidget);
    expect(find.bySemanticsIdentifier('reset-data'), findsOneWidget);
  });

  testWidgets('toggle-ids renames user-name and login-submit', (
    WidgetTester tester,
  ) async {
    await tester.pumpWidget(const FahisDemoApp());

    await tester.tap(find.bySemanticsIdentifier('nav-settings'));
    await tester.pumpAndSettle();

    await tester.tap(find.bySemanticsIdentifier('toggle-ids'));
    await tester.pumpAndSettle();

    await tester.pageBack();
    await tester.pumpAndSettle();

    await tester.tap(find.bySemanticsIdentifier('nav-login'));
    await tester.pumpAndSettle();

    expect(find.bySemanticsIdentifier('user-name'), findsNothing);
    expect(find.bySemanticsIdentifier('login-submit'), findsNothing);
    expect(find.bySemanticsIdentifier('username-field'), findsOneWidget);
    expect(find.bySemanticsIdentifier('submit-login'), findsOneWidget);
  });

  testWidgets('toggle-rtl-defect forces LTR on login form in Arabic', (
    WidgetTester tester,
  ) async {
    await tester.pumpWidget(const FahisDemoApp());

    await tester.tap(find.bySemanticsIdentifier('nav-settings'));
    await tester.pumpAndSettle();
    await tester.tap(find.bySemanticsIdentifier('toggle-rtl-defect'));
    await tester.pumpAndSettle();

    await tester.pageBack();
    await tester.pumpAndSettle();

    await tester.tap(find.bySemanticsIdentifier('nav-login'));
    await tester.pumpAndSettle();

    final BuildContext formContext = tester.element(
      find.bySemanticsIdentifier('login-form'),
    );
    expect(Directionality.of(formContext), TextDirection.ltr);
  });

  testWidgets('lang-toggle switches to English LTR and back to Arabic RTL', (
    WidgetTester tester,
  ) async {
    await tester.pumpWidget(const FahisDemoApp());

    BuildContext homeContext = tester.element(
      find.bySemanticsIdentifier('home-root'),
    );
    expect(Directionality.of(homeContext), TextDirection.rtl);
    expect(find.text('فاحص'), findsOneWidget);

    await tester.tap(find.bySemanticsIdentifier('lang-toggle'));
    await tester.pump();

    homeContext = tester.element(find.bySemanticsIdentifier('home-root'));
    expect(Directionality.of(homeContext), TextDirection.ltr);
    expect(find.text('Fahis Demo'), findsOneWidget);

    await tester.tap(find.bySemanticsIdentifier('lang-toggle'));
    await tester.pump();

    homeContext = tester.element(find.bySemanticsIdentifier('home-root'));
    expect(Directionality.of(homeContext), TextDirection.rtl);
    expect(find.text('فاحص'), findsOneWidget);
  });

  testWidgets('password field obscures text', (WidgetTester tester) async {
    await tester.pumpWidget(const FahisDemoApp());

    await tester.tap(find.bySemanticsIdentifier('nav-login'));
    await tester.pumpAndSettle();

    final TextField passwordField = tester.widget<TextField>(
      find.descendant(
        of: find.bySemanticsIdentifier('password'),
        matching: find.byType(TextField),
      ),
    );
    expect(passwordField.obscureText, isTrue);
  });

  testWidgets('long list scrolls to item-500', (WidgetTester tester) async {
    await tester.pumpWidget(const FahisDemoApp());

    await tester.tap(find.bySemanticsIdentifier('nav-list'));
    await tester.pumpAndSettle();

    await tester.scrollUntilVisible(
      find.bySemanticsIdentifier('item-500'),
      1000.0,
      scrollable: find.descendant(
        of: find.bySemanticsIdentifier('long-list'),
        matching: find.byType(Scrollable),
      ),
      maxScrolls: 100,
    );
    expect(find.bySemanticsIdentifier('item-500'), findsOneWidget);
  });

  testWidgets('delayed screen shows Ready only after 2 seconds', (
    WidgetTester tester,
  ) async {
    await tester.pumpWidget(const FahisDemoApp());

    await tester.tap(find.bySemanticsIdentifier('lang-toggle'));
    await tester.pump();

    await tester.tap(find.bySemanticsIdentifier('nav-delayed'));
    await tester.pumpAndSettle();

    await tester.tap(find.bySemanticsIdentifier('delay-start'));
    await tester.pump(const Duration(milliseconds: 1900));
    expect(find.text('Ready'), findsNothing);

    await tester.pump(const Duration(milliseconds: 200));
    expect(find.text('Ready'), findsOneWidget);
  });

  testWidgets('cards can be focused with arrow keys and activated with Enter', (
    WidgetTester tester,
  ) async {
    await tester.pumpWidget(const FahisDemoApp());

    await tester.tap(find.bySemanticsIdentifier('nav-cards'));
    await tester.pumpAndSettle();

    // First arrowDown focuses the leading BackButton in the AppBar;
    // second arrowDown moves focus down to a card.
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.pump();
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.pump();
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pump();

    expect(
      find.descendant(
        of: find.bySemanticsIdentifier('card-selected'),
        matching: find.textContaining('card-'),
      ),
      findsOneWidget,
    );
  });

  testWidgets(
    'reset-data clears unicode text, login fields, card selection, and language',
    (WidgetTester tester) async {
      await tester.pumpWidget(const FahisDemoApp());

      // Switch to English
      await tester.tap(find.bySemanticsIdentifier('lang-toggle'));
      await tester.pump();
      expect(find.text('Fahis Demo'), findsOneWidget);

      // Log in
      await tester.tap(find.bySemanticsIdentifier('nav-login'));
      await tester.pumpAndSettle();
      await tester.enterText(
        find.bySemanticsIdentifier('user-name'),
        'fahis-user',
      );
      await tester.enterText(
        find.bySemanticsIdentifier('password'),
        'secret-pass',
      );
      await tester.tap(find.bySemanticsIdentifier('login-submit'));
      await tester.pumpAndSettle();
      expect(find.text('Welcome'), findsOneWidget);

      // Enter Unicode text
      await tester.tap(find.bySemanticsIdentifier('nav-unicode'));
      await tester.pumpAndSettle();
      await tester.enterText(
        find.bySemanticsIdentifier('unicode-input'),
        'مرحبا 123',
      );
      await tester.pump();
      await tester.tap(find.bySemanticsIdentifier('back'));
      await tester.pumpAndSettle();

      // Select a card
      await tester.tap(find.bySemanticsIdentifier('nav-cards'));
      await tester.pumpAndSettle();
      await tester.tap(find.bySemanticsIdentifier('card-2'));
      await tester.pump();
      expect(
        find.descendant(
          of: find.bySemanticsIdentifier('card-selected'),
          matching: find.text('card-2'),
        ),
        findsOneWidget,
      );
      await tester.tap(find.bySemanticsIdentifier('back'));
      await tester.pumpAndSettle();

      // Reset data in Settings
      await tester.tap(find.bySemanticsIdentifier('nav-settings'));
      await tester.pumpAndSettle();
      await tester.tap(find.bySemanticsIdentifier('reset-data'));
      await tester.pump();
      await tester.tap(find.bySemanticsIdentifier('back'));
      await tester.pumpAndSettle();

      // Language back to Arabic / RTL and login cleared
      final BuildContext homeContext = tester.element(
        find.bySemanticsIdentifier('home-root'),
      );
      expect(Directionality.of(homeContext), TextDirection.rtl);
      expect(find.text('فاحص'), findsOneWidget);

      // Login fields cleared
      await tester.tap(find.bySemanticsIdentifier('nav-login'));
      await tester.pumpAndSettle();
      final TextField userField = tester.widget<TextField>(
        find.descendant(
          of: find.bySemanticsIdentifier('user-name'),
          matching: find.byType(TextField),
        ),
      );
      final TextField passField = tester.widget<TextField>(
        find.descendant(
          of: find.bySemanticsIdentifier('password'),
          matching: find.byType(TextField),
        ),
      );
      expect(userField.controller?.text, isEmpty);
      expect(passField.controller?.text, isEmpty);
      await tester.tap(find.bySemanticsIdentifier('back'));
      await tester.pumpAndSettle();

      // Unicode text cleared
      await tester.tap(find.bySemanticsIdentifier('nav-unicode'));
      await tester.pumpAndSettle();
      final TextField unicodeField = tester.widget<TextField>(
        find.descendant(
          of: find.bySemanticsIdentifier('unicode-input'),
          matching: find.byType(TextField),
        ),
      );
      expect(unicodeField.controller?.text, isEmpty);
      expect(find.text('مرحبا 123'), findsNothing);
      await tester.tap(find.bySemanticsIdentifier('back'));
      await tester.pumpAndSettle();

      // Card selection cleared
      await tester.tap(find.bySemanticsIdentifier('nav-cards'));
      await tester.pumpAndSettle();
      expect(
        find.descendant(
          of: find.bySemanticsIdentifier('card-selected'),
          matching: find.text('لا يوجد تحديد'),
        ),
        findsOneWidget,
      );
    },
  );

  testWidgets('every secondary screen exposes back control and returns home', (
    WidgetTester tester,
  ) async {
    await tester.pumpWidget(const FahisDemoApp());

    for (final String navId in const [
      'nav-login',
      'nav-list',
      'nav-delayed',
      'nav-unicode',
      'nav-cards',
      'nav-settings',
    ]) {
      await tester.tap(find.bySemanticsIdentifier(navId));
      await tester.pumpAndSettle();

      expect(find.bySemanticsIdentifier('back'), findsOneWidget);
      await tester.tap(find.bySemanticsIdentifier('back'));
      await tester.pumpAndSettle();

      expect(find.bySemanticsIdentifier('home-root'), findsOneWidget);
    }
  });
}
