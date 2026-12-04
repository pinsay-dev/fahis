#!/bin/sh
# Builds the simulator app: prints <dir>/build/DemoNativeIOS.app
set -eu
dir=$(cd "$(dirname "$0")" && pwd)
xcodebuild -project "$dir/DemoNativeIOS.xcodeproj" -scheme DemoNativeIOS -configuration Debug \
  -sdk iphonesimulator -derivedDataPath "$dir/build/dd" CODE_SIGNING_ALLOWED=NO build >&2
rm -rf "$dir/build/DemoNativeIOS.app"
cp -R "$dir/build/dd/Build/Products/Debug-iphonesimulator/DemoNativeIOS.app" "$dir/build/DemoNativeIOS.app"
echo "$dir/build/DemoNativeIOS.app"
