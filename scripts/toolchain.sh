#!/usr/bin/env bash
# Source this script from the repository root on a Linux x86-64 build host.
set -euo pipefail
tools_dir="${MAX_TOOLS_DIR:-$PWD/build/tools}"
mkdir -p "$tools_dir"
fetch(){ local name="$1" url="$2"; if ! test -f "$tools_dir/$name"; then if ! curl --retry 3 -fLsS "$url" -o "$tools_dir/$name.tmp"; then curl --retry 3 -fLsS "${url/https:\/\/repo.maven.apache.org\/maven2/https:\/\/maven-central.storage-download.googleapis.com\/maven2}" -o "$tools_dir/$name.tmp"; fi; mv "$tools_dir/$name.tmp" "$tools_dir/$name"; fi; }
fetch build.zip https://dl.google.com/android/repository/build-tools_r35_linux.zip
fetch platform.zip https://dl.google.com/android/repository/platform-35_r02.zip
fetch ndk.zip https://dl.google.com/android/repository/android-ndk-r27c-linux.zip
fetch ecj.jar https://repo.maven.apache.org/maven2/org/eclipse/jdt/ecj/3.38.0/ecj-3.38.0.jar
fetch zxing.jar https://repo.maven.apache.org/maven2/com/google/zxing/core/3.5.3/core-3.5.3.jar
(cd "$tools_dir"; sha256sum -c "$OLDPWD/scripts/toolchain.sha256")
(cd "$tools_dir"; unzip -qo build.zip; unzip -qo platform.zip; unzip -qo ndk.zip 'android-ndk-r27c/toolchains/llvm/prebuilt/linux-x86_64/*')
export NDK_BIN="$tools_dir/android-ndk-r27c/toolchains/llvm/prebuilt/linux-x86_64/bin"
export BUILD_TOOLS="$tools_dir/android-15" PLATFORM_JAR="$tools_dir/android-35/android.jar"
export ECJ_JAR="$tools_dir/ecj.jar" ZXING_JAR="$tools_dir/zxing.jar"
