#!/usr/bin/env bash
set -euo pipefail
adb install -r dist/MAX-Share-Android.apk
adb shell pm grant share.max.app android.permission.POST_NOTIFICATIONS
adb shell am start -W -n share.max.app/.Main
for attempt in $(seq 1 30); do
 adb shell uiautomator dump /sdcard/max-ui.xml >/dev/null 2>&1 || true
 if adb shell cat /sdcard/max-ui.xml | grep -q 'File transfer'; then
   echo "Android WebView reached the live file transfer panel."
   adb shell input keyevent KEYCODE_HOME
   adb shell dumpsys activity services share.max.app | grep -F 'share.max.app/.Hub'
   exit 0
 fi
 sleep 2
done
adb shell cat /sdcard/max-ui.xml
adb logcat -d -s AndroidRuntime ActivityManager | tail -80
exit 1
