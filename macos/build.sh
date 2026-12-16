#!/bin/sh
set -eu

app=bin/Paddock.app
mkdir -p "$app/Contents/MacOS"
cp macos/Info.plist "$app/Contents/Info.plist"
MACOSX_DEPLOYMENT_TARGET=13.0 xcrun swiftc -parse-as-library -O macos/main.swift -o "$app/Contents/MacOS/Paddock"
codesign --force --sign - "$app"
