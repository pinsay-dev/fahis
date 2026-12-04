import 'dart:async';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

void main() {
  runApp(const FahisDemoApp());
}

class DemoState extends ChangeNotifier {
  String lang = 'ar';
  bool changedIds = false;
  bool rtlDefect = false;
  bool loggedIn = false;
  String selectedCard = '';
  String unicodeText = '';

  bool get isAr => lang == 'ar';
  TextDirection get textDirection =>
      isAr ? TextDirection.rtl : TextDirection.ltr;

  void toggleLang() {
    lang = isAr ? 'en' : 'ar';
    notifyListeners();
  }

  void setChangedIds(bool value) {
    changedIds = value;
    notifyListeners();
  }

  void setRtlDefect(bool value) {
    rtlDefect = value;
    notifyListeners();
  }

  void markLoggedIn() {
    loggedIn = true;
    notifyListeners();
  }

  void selectCard(String cardId) {
    selectedCard = cardId;
    notifyListeners();
  }

  void setUnicodeText(String value) {
    unicodeText = value;
    notifyListeners();
  }

  void reset() {
    lang = 'ar';
    changedIds = false;
    rtlDefect = false;
    loggedIn = false;
    selectedCard = '';
    unicodeText = '';
    notifyListeners();
  }
}

class FahisDemoApp extends StatefulWidget {
  const FahisDemoApp({super.key});

  @override
  State<FahisDemoApp> createState() => _FahisDemoAppState();
}

class _FahisDemoAppState extends State<FahisDemoApp> {
  final DemoState _state = DemoState();

  @override
  void dispose() {
    _state.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable: _state,
      builder: (context, _) {
        return MaterialApp(
          title: 'Fahis Demo',
          debugShowCheckedModeBanner: false,
          builder: (context, child) {
            return Directionality(
              textDirection: _state.textDirection,
              child: child ?? const SizedBox.shrink(),
            );
          },
          home: HomeScreen(state: _state),
        );
      },
    );
  }
}

class HomeScreen extends StatelessWidget {
  const HomeScreen({super.key, required this.state});

  final DemoState state;

  void _open(BuildContext context, Widget screen) {
    Navigator.of(context).push(
      MaterialPageRoute<void>(builder: (_) => screen),
    );
  }

  @override
  Widget build(BuildContext context) {
    final bool isAr = state.isAr;
    final String titleText = state.loggedIn
        ? (isAr ? 'مرحبًا' : 'Welcome')
        : (isAr ? 'فاحص' : 'Fahis Demo');

    return Scaffold(
      appBar: AppBar(
        title: Semantics(
          identifier: 'home-title',
          header: true,
          container: true,
          child: Text(titleText),
        ),
        actions: [
          Semantics(
            identifier: 'lang-toggle',
            container: true,
            button: true,
            child: TextButton(
              onPressed: state.toggleLang,
              child: Text(isAr ? 'EN' : 'AR'),
            ),
          ),
        ],
      ),
      body: Semantics(
        identifier: 'home-root',
        container: true,
        explicitChildNodes: true,
        child: ListView(
          padding: const EdgeInsets.all(16),
          children: [
            _NavButton(
              id: 'nav-login',
              label: isAr ? 'تسجيل الدخول' : 'Login',
              onPressed: () => _open(context, LoginScreen(state: state)),
            ),
            _NavButton(
              id: 'nav-list',
              label: isAr ? 'القائمة الطويلة' : 'Long List',
              onPressed: () => _open(context, LongListScreen(state: state)),
            ),
            _NavButton(
              id: 'nav-delayed',
              label: isAr ? 'الاستجابة المؤجلة' : 'Delayed',
              onPressed: () => _open(context, DelayedScreen(state: state)),
            ),
            _NavButton(
              id: 'nav-unicode',
              label: isAr ? 'النصوص والترميز' : 'Unicode',
              onPressed: () => _open(context, UnicodeScreen(state: state)),
            ),
            _NavButton(
              id: 'nav-cards',
              label: isAr ? 'البطاقات' : 'Cards',
              onPressed: () => _open(context, CardsScreen(state: state)),
            ),
            _NavButton(
              id: 'nav-settings',
              label: isAr ? 'الإعدادات' : 'Settings',
              onPressed: () => _open(context, SettingsScreen(state: state)),
            ),
          ],
        ),
      ),
    );
  }
}

class _NavButton extends StatelessWidget {
  const _NavButton({
    required this.id,
    required this.label,
    required this.onPressed,
  });

  final String id;
  final String label;
  final VoidCallback onPressed;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.only(bottom: 12),
      child: Semantics(
        identifier: id,
        container: true,
        button: true,
        child: ElevatedButton(
          onPressed: onPressed,
          child: Text(label),
        ),
      ),
    );
  }
}

class LoginScreen extends StatefulWidget {
  const LoginScreen({super.key, required this.state});

  final DemoState state;

  @override
  State<LoginScreen> createState() => _LoginScreenState();
}

class _LoginScreenState extends State<LoginScreen> {
  final TextEditingController _userController = TextEditingController();
  final TextEditingController _passwordController = TextEditingController();
  bool _showError = false;

  @override
  void dispose() {
    _userController.dispose();
    _passwordController.dispose();
    super.dispose();
  }

  void _submit() {
    if (_userController.text.trim().isEmpty) {
      setState(() {
        _showError = true;
      });
      return;
    }
    setState(() {
      _showError = false;
    });
    widget.state.markLoggedIn();
    Navigator.of(context).popUntil((route) => route.isFirst);
  }

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable: widget.state,
      builder: (context, _) {
        final bool isAr = widget.state.isAr;
        final String userId =
            widget.state.changedIds ? 'username-field' : 'user-name';
        final String submitId =
            widget.state.changedIds ? 'submit-login' : 'login-submit';
        final TextDirection formDirection =
            (widget.state.rtlDefect && isAr)
                ? TextDirection.ltr
                : widget.state.textDirection;

        return Scaffold(
          appBar: AppBar(
            leading: Semantics(
              identifier: 'back',
              container: true,
              button: true,
              child: BackButton(),
            ),
            title: Text(isAr ? 'تسجيل الدخول' : 'Login'),
          ),
          body: Directionality(
            textDirection: formDirection,
            child: Semantics(
              identifier: 'login-form',
              container: true,
              explicitChildNodes: true,
              child: Padding(
                padding: const EdgeInsets.all(16),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    Semantics(
                      identifier: userId,
                      container: true,
                      textField: true,
                      child: TextField(
                        controller: _userController,
                        decoration: InputDecoration(
                          labelText: isAr ? 'اسم المستخدم' : 'User name',
                          border: const OutlineInputBorder(),
                        ),
                      ),
                    ),
                    const SizedBox(height: 12),
                    Semantics(
                      identifier: 'password',
                      container: true,
                      textField: true,
                      child: TextField(
                        controller: _passwordController,
                        obscureText: true,
                        decoration: InputDecoration(
                          labelText: isAr ? 'كلمة المرور' : 'Password',
                          border: const OutlineInputBorder(),
                        ),
                      ),
                    ),
                    const SizedBox(height: 16),
                    Semantics(
                      identifier: submitId,
                      container: true,
                      button: true,
                      child: ElevatedButton(
                        onPressed: _submit,
                        child: Text(isAr ? 'دخول' : 'Sign in'),
                      ),
                    ),
                    if (_showError) ...[
                      const SizedBox(height: 12),
                      Semantics(
                        identifier: 'login-error',
                        container: true,
                        child: Text(
                          isAr
                              ? 'اسم المستخدم مطلوب'
                              : 'User name is required',
                          style: const TextStyle(color: Colors.red),
                        ),
                      ),
                    ],
                  ],
                ),
              ),
            ),
          ),
        );
      },
    );
  }
}

class LongListScreen extends StatelessWidget {
  const LongListScreen({super.key, required this.state});

  final DemoState state;

  @override
  Widget build(BuildContext context) {
    final bool isAr = state.isAr;
    return Scaffold(
      appBar: AppBar(
        leading: Semantics(
          identifier: 'back',
          container: true,
          button: true,
          child: BackButton(),
        ),
        title: Text(isAr ? 'القائمة الطويلة' : 'Long List'),
      ),
      body: Semantics(
        identifier: 'long-list',
        container: true,
        explicitChildNodes: true,
        child: ListView.builder(
          itemCount: 500,
          itemBuilder: (context, index) {
            final int n = index + 1;
            return Semantics(
              identifier: 'item-$n',
              container: true,
              child: ListTile(
                title: Text(isAr ? 'عنصر $n' : 'Item $n'),
              ),
            );
          },
        ),
      ),
    );
  }
}

class DelayedScreen extends StatefulWidget {
  const DelayedScreen({super.key, required this.state});

  final DemoState state;

  @override
  State<DelayedScreen> createState() => _DelayedScreenState();
}

class _DelayedScreenState extends State<DelayedScreen> {
  Timer? _timer;
  String _phase = 'idle';

  @override
  void dispose() {
    _timer?.cancel();
    super.dispose();
  }

  void _start() {
    _timer?.cancel();
    setState(() {
      _phase = 'loading';
    });
    _timer = Timer(const Duration(seconds: 2), () {
      if (!mounted) return;
      setState(() {
        _phase = 'ready';
      });
    });
  }

  @override
  Widget build(BuildContext context) {
    final bool isAr = widget.state.isAr;
    final String statusText = switch (_phase) {
      'loading' => isAr ? 'جارٍ التحميل...' : 'Loading...',
      'ready' => isAr ? 'جاهز' : 'Ready',
      _ => isAr ? 'في الانتظار' : 'Idle',
    };

    return Scaffold(
      appBar: AppBar(
        leading: Semantics(
          identifier: 'back',
          container: true,
          button: true,
          child: BackButton(),
        ),
        title: Text(isAr ? 'الاستجابة المؤجلة' : 'Delayed'),
      ),
      body: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Semantics(
              identifier: 'delay-start',
              container: true,
              button: true,
              child: ElevatedButton(
                onPressed: _start,
                child: Text(isAr ? 'ابدأ' : 'Start'),
              ),
            ),
            const SizedBox(height: 16),
            Semantics(
              identifier: 'delay-status',
              container: true,
              child: Text(statusText),
            ),
          ],
        ),
      ),
    );
  }
}

class UnicodeScreen extends StatefulWidget {
  const UnicodeScreen({super.key, required this.state});

  final DemoState state;

  @override
  State<UnicodeScreen> createState() => _UnicodeScreenState();
}

class _UnicodeScreenState extends State<UnicodeScreen> {
  late final TextEditingController _controller;

  @override
  void initState() {
    super.initState();
    _controller = TextEditingController(text: widget.state.unicodeText);
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable: widget.state,
      builder: (context, _) {
        final bool isAr = widget.state.isAr;
        return Scaffold(
          appBar: AppBar(
            leading: Semantics(
              identifier: 'back',
              container: true,
              button: true,
              child: BackButton(),
            ),
            title: Text(isAr ? 'النصوص والترميز' : 'Unicode'),
          ),
          body: Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Semantics(
                  identifier: 'unicode-input',
                  container: true,
                  textField: true,
                  child: TextField(
                    controller: _controller,
                    onChanged: widget.state.setUnicodeText,
                    decoration: InputDecoration(
                      labelText: isAr ? 'أدخل نصًا' : 'Enter text',
                      border: const OutlineInputBorder(),
                    ),
                  ),
                ),
                const SizedBox(height: 16),
                Semantics(
                  identifier: 'unicode-echo',
                  container: true,
                  child: Text(widget.state.unicodeText),
                ),
                const SizedBox(height: 16),
                Semantics(
                  identifier: 'mixed-text',
                  container: true,
                  child: const Text('رقم الطلب: ORD-2026-42'),
                ),
                const SizedBox(height: 12),
                Semantics(
                  identifier: 'bidi-text',
                  container: true,
                  child: const Text('\u200Fمرحبا'),
                ),
              ],
            ),
          ),
        );
      },
    );
  }
}

class CardsScreen extends StatelessWidget {
  const CardsScreen({super.key, required this.state});

  final DemoState state;

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable: state,
      builder: (context, _) {
        final bool isAr = state.isAr;
        final String selectedText = state.selectedCard.isEmpty
            ? (isAr ? 'لا يوجد تحديد' : 'None')
            : state.selectedCard;

        return Scaffold(
          appBar: AppBar(
            leading: Semantics(
              identifier: 'back',
              container: true,
              button: true,
              child: BackButton(),
            ),
            title: Text(isAr ? 'البطاقات' : 'Cards'),
          ),
          body: Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Semantics(
                  identifier: 'card-selected',
                  container: true,
                  child: Text(selectedText),
                ),
                const SizedBox(height: 16),
                Wrap(
                  spacing: 12,
                  runSpacing: 12,
                  children: List<Widget>.generate(6, (index) {
                    final int n = index + 1;
                    final String id = 'card-$n';
                    return _FocusableCard(
                      id: id,
                      label: isAr ? 'بطاقة $n' : 'Card $n',
                      selected: state.selectedCard == id,
                      onSelect: () => state.selectCard(id),
                    );
                  }),
                ),
              ],
            ),
          ),
        );
      },
    );
  }
}

class _FocusableCard extends StatefulWidget {
  const _FocusableCard({
    required this.id,
    required this.label,
    required this.selected,
    required this.onSelect,
  });

  final String id;
  final String label;
  final bool selected;
  final VoidCallback onSelect;

  @override
  State<_FocusableCard> createState() => _FocusableCardState();
}

class _FocusableCardState extends State<_FocusableCard> {
  bool _focused = false;

  static const Map<ShortcutActivator, Intent> _shortcuts = {
    SingleActivator(LogicalKeyboardKey.select): ActivateIntent(),
    SingleActivator(LogicalKeyboardKey.enter): ActivateIntent(),
    SingleActivator(LogicalKeyboardKey.space): ActivateIntent(),
  };

  @override
  Widget build(BuildContext context) {
    final Color borderColor = _focused
        ? Colors.blue
        : (widget.selected ? Colors.green : Colors.grey);

    return Semantics(
      identifier: widget.id,
      container: true,
      button: true,
      selected: widget.selected,
      child: FocusableActionDetector(
        shortcuts: _shortcuts,
        actions: <Type, Action<Intent>>{
          ActivateIntent: CallbackAction<ActivateIntent>(
            onInvoke: (_) {
              widget.onSelect();
              return null;
            },
          ),
        },
        onShowFocusHighlight: (focused) {
          setState(() {
            _focused = focused;
          });
        },
        child: GestureDetector(
          onTap: widget.onSelect,
          child: Container(
            width: 140,
            height: 80,
            alignment: Alignment.center,
            decoration: BoxDecoration(
              borderRadius: BorderRadius.circular(8),
              border: Border.all(
                color: borderColor,
                width: _focused ? 3 : 1.5,
              ),
            ),
            child: Text(widget.label),
          ),
        ),
      ),
    );
  }
}

class SettingsScreen extends StatelessWidget {
  const SettingsScreen({super.key, required this.state});

  final DemoState state;

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable: state,
      builder: (context, _) {
        final bool isAr = state.isAr;
        return Scaffold(
          appBar: AppBar(
            leading: Semantics(
              identifier: 'back',
              container: true,
              button: true,
              child: BackButton(),
            ),
            title: Text(isAr ? 'الإعدادات' : 'Settings'),
          ),
          body: ListView(
            padding: const EdgeInsets.all(16),
            children: [
              Semantics(
                identifier: 'toggle-ids',
                container: true,
                toggled: state.changedIds,
                child: SwitchListTile(
                  title: Text(
                    isAr
                        ? 'تبديل معرّفات تسجيل الدخول'
                        : 'Toggle login IDs',
                  ),
                  value: state.changedIds,
                  onChanged: state.setChangedIds,
                ),
              ),
              Semantics(
                identifier: 'toggle-rtl-defect',
                container: true,
                toggled: state.rtlDefect,
                child: SwitchListTile(
                  title: Text(
                    isAr ? 'تفعيل خلل RTL' : 'Enable RTL defect',
                  ),
                  value: state.rtlDefect,
                  onChanged: state.setRtlDefect,
                ),
              ),
              const SizedBox(height: 16),
              Semantics(
                identifier: 'reset-data',
                container: true,
                button: true,
                child: ElevatedButton(
                  onPressed: state.reset,
                  child: Text(isAr ? 'إعادة تعيين البيانات' : 'Reset data'),
                ),
              ),
            ],
          ),
        );
      },
    );
  }
}
