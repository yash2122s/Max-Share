#!/usr/bin/env bash
# Build with Android SDK Platform 35, Build Tools 35.0.0 and NDK r27c on Linux.
set -euo pipefail
cd "$(dirname "$0")/.."
: "${PLATFORM_JAR:=$ANDROID_HOME/platforms/android-35/android.jar}"
: "${BUILD_TOOLS:=$ANDROID_HOME/build-tools/35.0.0}"
: "${NDK_BIN:=$ANDROID_NDK_HOME/toolchains/llvm/prebuilt/linux-x86_64/bin}"
: "${ECJ_JAR:?Set ECJ_JAR to Eclipse ECJ 3.38.0}"
: "${ZXING_JAR:?Set ZXING_JAR to ZXing core 3.5.3}"
export MAX_KEYPASS
out=build/android
rm -rf "$out"
mkdir -p "$out"/{classes,dex,apk/lib} dist
java -jar "$ECJ_JAR" -1.8 -proc:none -bootclasspath "$PLATFORM_JAR:$BUILD_TOOLS/core-lambda-stubs.jar" -classpath "$ZXING_JAR" -d "$out/classes" android/src/share/max/app/*.java
(cd "$out/classes" && zip -qr ../classes.jar .)
"$BUILD_TOOLS/d8" --release --min-api 30 --lib "$PLATFORM_JAR" --output "$out/dex" "$out/classes.jar" "$ZXING_JAR"
"$BUILD_TOOLS/aapt" package -f -M android/AndroidManifest.xml -S android/res -I "$PLATFORM_JAR" -F "$out/raw.apk"
cp "$out/dex/classes.dex" "$out/apk/"
for row in 'arm64-v8a arm64 aarch64-linux-android' 'armeabi-v7a arm armv7a-linux-androideabi' 'x86_64 amd64 x86_64-linux-android' 'x86 386 i686-linux-android'; do
 read -r abi arch target <<< "$row"
 mkdir -p "$out/apk/lib/$abi"
 CGO_ENABLED=1 GOOS=android GOARCH="$arch" CC="$NDK_BIN/${target}30-clang" go build -p 3 -trimpath -buildvcs=false -ldflags="-s -w -buildid= -linkmode=external -extldflags=-Wl,-z,max-page-size=16384" -o "$out/apk/lib/$abi/libmaxshare.so" .
done
(cd "$out/apk" && zip -q -r -6 ../raw.apk classes.dex lib)
python3 scripts/apk_layout.py canonical "$out/raw.apk" "$out/canonical.apk"
"$BUILD_TOOLS/zipalign" -f -P 16 4 "$out/canonical.apk" "$out/aligned.apk"
if [[ -n "${MAX_KEYSTORE:-}" ]]; then
"$BUILD_TOOLS/apksigner" sign --v4-signing-enabled false --ks "$MAX_KEYSTORE" --ks-pass env:MAX_KEYPASS --key-pass env:MAX_KEYPASS --ks-key-alias maxshare --out dist/MAX-Share-Android.apk "$out/aligned.apk"
else
python3 scripts/apk_layout.py attach "$out/aligned.apk" release/android-signature.json dist/MAX-Share-Android.apk
fi
"$BUILD_TOOLS/apksigner" verify --verbose --print-certs dist/MAX-Share-Android.apk
