# Explore-Compile-Replay examples

This folder holds a hand-written [Explore-Compile-Replay](https://github.com/pierridotite/explore-compile-replay)
(ECR) trace for the Fahis native demo apps, its test parameters and a Fahis config that allows it. The page
[Replay Explore-Compile-Replay Traces](../../docs/en/ecr-replay.md) explains the format and the commands.

| File | What it is |
|---|---|
| `traces/native-login-ar.trace.json` | An `ecr.trace/0` trace: Layla signs in with an Arabic name, right to left. |
| `traces/native-login-ar.params.json` | The test value of the secret parameter `PASSWORD`. Public test data: the demo accepts any non-empty password. |
| `fahis.config.json` | A Fahis config with two targets, `android` (`emulator-5580`) and `ios` (replace `SIMULATOR-UUID` with the UDID of a `fahis-*` simulator). |
| `EVIDENCE.md` | The live replays of these traces on an emulator and a simulator (written after the live run). |

## The trace

`native-login-ar` works on both platforms (it has no `context.platform`) against the twin native demos,
[`demo-native-android`](../demo-native-android/README.en.md) and [`demo-native-ios`](../demo-native-ios/README.en.md):

1. `open`: launch `dev.pinsay.fahis.demo.nativeapp` with a clean state; the Arabic title `تسجيل الدخول` is visible.
2. `user-field`, `user`: tap the field `user` and type `مستخدم تجريبي`; the `echo` text mirrors it.
3. `password-field`, `password`: tap the field `password` and type the secret parameter `PASSWORD`; `keyboard` closes the keyboard.
4. `login`: tap the button `login`.

Fields and buttons are found by id (`user`, `password`, `login`); checks use Arabic text. Both demos have the same ids
and the same Arabic texts, so one trace serves both. The iOS app id is given when you compile or replay
(`--app-ios`).

The demos show nothing new after a login with a non-empty user name: the `error` text only appears when the user name
is empty. So the last checkpoint, `no-error`, is `notVisible` on the empty-user error `اسم المستخدم مطلوب`.

## The three commands

Run them from this folder. The first compiles the trace to a Fahis test, the others replay it:

```sh
fahis ecr compile traces/native-login-ar.trace.json --out compiled --app-ios dev.pinsay.fahis.demo.nativeios
fahis ecr replay traces/native-login-ar.trace.json --params traces/native-login-ar.params.json --target android
fahis ecr replay traces/native-login-ar.trace.json --params traces/native-login-ar.params.json --target ios --app-ios dev.pinsay.fahis.demo.nativeios
```

`fahis.config.json` in this folder is found automatically. Build and install the demos first (see their READMEs). The
secret comes from the params file, or from the environment variable `ECR_PARAM_PASSWORD`, which wins. Fahis passes it to
the app only through that variable (listed in `allowedSecretEnv`); the compiled test and its map never contain the value.

## Tiny Todo traces from mobile-agent-testers

[mobile-agent-testers](https://github.com/pierridotite/mobile-agent-testers) ships ECR traces for its Tiny Todo
app in [`traces/demo-app/malik/`](https://github.com/pierridotite/mobile-agent-testers/tree/main/traces/demo-app/malik).
The app is not in this repo: clone mobile-agent-testers, build its `demo-app` yourself and install it on the
emulator. Then replay a trace from your clone of that repo (its values for the parameters are in its own params files):

```sh
fahis ecr replay <path to the trace> --params <params.json> --target android
```

`com.example.tinytodo` is already in `allowedApps` of `fahis.config.json`.
