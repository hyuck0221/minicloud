#!/bin/sh
set -eu
output="$PWD/../build/native"
mkdir -p "$output/bin"
export ANDROID_NDK_HOME="${ANDROID_NDK_HOME:-$ANDROID_HOME/ndk/28.2.13676358}"
export PATH="$output/bin:$PATH"
GOBIN="$output/bin" go install golang.org/x/mobile/cmd/gomobile golang.org/x/mobile/cmd/gobind
gomobile bind -androidapi 30 -target=android -o "$output/protocol.aar" .
