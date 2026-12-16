# Replay mobile-agent-testers traces with Fahis

[العربية](README.md)

[mobile-agent-testers](https://github.com/pierridotite/mobile-agent-testers) lets AI agents test a mobile app and can keep
the path an agent took as an [Explore-Compile-Replay](https://github.com/pierridotite/explore-compile-replay) (ECR)
trace. This example takes the two traces it keeps for its demo app, Tiny Todo, compiles them with `fahis ecr compile` and
replays them on an Android emulator with `fahis ecr replay`. No model is used.

This example is part of Fahis. It is not affiliated with mobile-agent-testers or endorsed by it. Nothing of
mobile-agent-testers is copied here: you clone it, and the workflow checks it out, at commit
[`9c921cb`](https://github.com/pierridotite/mobile-agent-testers/tree/9c921cbf3fcb0012d61cb6aa94cc4f94e1714cac). It is
under the [MIT license](https://github.com/pierridotite/mobile-agent-testers/blob/9c921cbf3fcb0012d61cb6aa94cc4f94e1714cac/LICENSE),
Copyright (c) 2026 Pierre Raffalli.

| File | What it is |
|---|---|
| `replay.sh` | Installs the app, compiles and replays both traces, and checks each result. |
| `fahis.config.json` | The Fahis config: the target `android` (`emulator-5554`), the allowed app and the secret parameter. |
| [`example-mobile-agent-testers.yml`](../../.github/workflows/example-mobile-agent-testers.yml) | The same on GitHub Actions. |

## Run it locally

You need Node.js 20, Java 17, the Android SDK (`ANDROID_HOME` set, `adb` on the `PATH`) and a running Android emulator. Use
Fahis 0.1.11 or later: earlier releases cannot always type the password
([Unicode Input](../../docs/en/unicode-input.md#which-releases-contain-the-keyboard)).

```sh
npm install -g @pinsay/fahis

git clone https://github.com/pierridotite/mobile-agent-testers
git -C mobile-agent-testers checkout 9c921cbf3fcb0012d61cb6aa94cc4f94e1714cac
(cd mobile-agent-testers/demo-app && npm ci && npx expo prebuild -p android --no-install && cd android && ./gradlew assembleRelease)

git clone https://github.com/pinsay-dev/fahis
sh fahis/examples/mobile-agent-testers/replay.sh mobile-agent-testers \
  mobile-agent-testers/demo-app/android/app/build/outputs/apk/release/app-release.apk
```

When `adb devices` shows another name than `emulator-5554`, change `device` in `fahis.config.json`.

## What you should see

| Trace | Result | Why |
|---|---|---|
| `tiny-todo-first-task` | `pass` | Anna signs up and adds a task; every check holds. |
| `tiny-todo-one-tasks` | `bug` | The app says "1 tasks" (bug 8 in its [list of deliberate bugs](https://github.com/pierridotite/mobile-agent-testers/blob/9c921cbf3fcb0012d61cb6aa94cc4f94e1714cac/demo-app/BUGS.md)). The trace recorded that failure, and the replay finds it again. |

`replay.sh` exits with 0 only when both results are these. The compiled tests are in `.fahis/compiled`, and the runs in
`.fahis/runs`.

## On GitHub Actions

The workflow has two jobs. `app` builds Tiny Todo. `replay` starts on a fresh runner, installs Fahis from npm, starts an
emulator and runs `replay.sh`. Its runs are
[here](https://github.com/pinsay-dev/fahis/actions/workflows/example-mobile-agent-testers.yml). To run it in your fork:

```sh
gh workflow run example-mobile-agent-testers.yml -f fahis_version=0.1.11
```

## Use your own traces

Put your app's ID in `allowedApps` and in the target's `app`, list each secret parameter in `allowedSecretEnv` as
`ECR_PARAM_<NAME>`, and replay:

```sh
fahis ecr replay my.trace.json --config fahis/examples/mobile-agent-testers/fahis.config.json \
  --platform android --target android --params my.params.json
```

A trace with no check is refused: a raw path of an agent needs at least one check first.
[Replay Explore-Compile-Replay Traces](../../docs/en/ecr-replay.md) lists what each step becomes and what is refused.

## Limits

- **Android only.** Both traces are recorded for Android. On an iOS simulator they do not get past `Continue`: the keyboard covers
  the button and has no Done or Hide key, and Fahis does not press Return, which can submit a form
  ([limits](../../docs/en/ecr-replay.md#limits)).
- One demo app, two traces and one emulator profile (Android 14, API 34) on GitHub Actions. Other apps and traces can behave
  differently.
- This example measures no speed. The timings in [`bench/ecr-demo-app`](../../bench/ecr-demo-app/README.md) come from a
  separate workflow that builds Fahis from source, not from the npm release used here.
