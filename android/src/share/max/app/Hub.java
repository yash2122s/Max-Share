package share.max.app;

import android.app.*;
import android.content.*;
import android.net.wifi.WifiManager;
import android.os.*;
import java.io.*;
import java.net.*;
import java.nio.file.*;
import java.util.*;
import java.util.concurrent.TimeUnit;

public class Hub extends Service {
  static volatile String error = "", session = "";
  java.lang.Process engine;
  WifiManager.MulticastLock multicast;
  PowerManager.WakeLock wake;
  WifiManager.WifiLock transferLock;
  FileObserver activityObserver;
  static volatile String lockState = "off";

  void updateLock() {
    try {
      boolean enabled = getSharedPreferences("radio", MODE_PRIVATE).getBoolean("latency", false);
      boolean active = enabled && engine != null && engine.isAlive()
          && new File(getFilesDir(), "wifi-active").exists();
      if (active && transferLock == null) {
        transferLock = getSystemService(WifiManager.class).createWifiLock(
            WifiManager.WIFI_MODE_FULL_LOW_LATENCY, "MAXShare:transfer");
        transferLock.setReferenceCounted(false);
      }
      if (active && !transferLock.isHeld()) transferLock.acquire();
      if (!active && transferLock != null && transferLock.isHeld()) transferLock.release();
      String next="API "+Build.VERSION.SDK_INT+" · "+(active?(transferLock.isHeld()?"LOW_LATENCY held":"acquire failed"):(enabled?"idle":"off (setting)"));
      if(!next.equals(lockState)) android.util.Log.i("MAXShare",next);
      lockState=next;
    } catch (RuntimeException unavailable) {
      lockState = "API "+Build.VERSION.SDK_INT+" lock failed "+unavailable;android.util.Log.w("MAXShare",lockState);
    }
  }
  final Handler handler = new Handler(Looper.getMainLooper());

  File sessionFile() {
    return new File(getFilesDir(), "session");
  }

  void addresses() {
    try {
      StringBuilder b = new StringBuilder();
      Enumeration<NetworkInterface> all = NetworkInterface.getNetworkInterfaces();
      while (all.hasMoreElements()) {
        Enumeration<InetAddress> ips = all.nextElement().getInetAddresses();
        while (ips.hasMoreElements()) {
          InetAddress ip = ips.nextElement();
          if (ip instanceof Inet4Address && !ip.isLoopbackAddress())
            b.append(ip.getHostAddress()).append(" ");
        }
      }
      Files.write(new File(getFilesDir(), "interfaces").toPath(), b.toString().getBytes("UTF-8"));
    } catch (Exception ignored) {
    }
  }

  String lastLogLine() {
    try {
      File log = new File(getFilesDir(), "engine.log");
      if (!log.exists()) return "";
      List<String> lines = Files.readAllLines(log.toPath());
      for (int i = lines.size() - 1; i >= 0; i--) {
        String s = lines.get(i).trim();
        if (!s.isEmpty()) return s;
      }
    } catch (Exception ignored) {
    }
    return "";
  }

  final Runnable monitor =
      new Runnable() {
        public void run() {
          try {
            if (engine == null) return;
            if (!engine.isAlive()) {
              String detail = lastLogLine();
              error =
                  "Transfer service exited ("
                      + engine.exitValue()
                      + ")."
                      + (detail.isEmpty() ? "" : "\n" + detail)
                      + "\nReopen MAX Share to restart.";
              session = "";
              stopSelf();
              return;
            }
            if (session.isEmpty() && sessionFile().exists())
              session = new String(Files.readAllBytes(sessionFile().toPath()), "UTF-8");
            updateLock();
            addresses();
            handler.postDelayed(this, session.isEmpty() ? 150 : 5000);
          } catch (Exception e) {
            error = e.toString();
            stopSelf();
          }
        }
      };

  public int onStartCommand(Intent intent, int flags, int start) {
    if (engine != null && engine.isAlive()) return START_STICKY;
    NotificationManager nm = getSystemService(NotificationManager.class);
    nm.createNotificationChannel(
        new NotificationChannel("hub", "File transfers", NotificationManager.IMPORTANCE_LOW));
    PendingIntent open =
        PendingIntent.getActivity(
            this, 0, new Intent(this, Main.class), PendingIntent.FLAG_IMMUTABLE);
    startForeground(
        9,
        new Notification.Builder(this, "hub")
            .setSmallIcon(android.R.drawable.stat_sys_upload)
            .setContentTitle("MAX Share is available")
            .setContentText("Listening for trusted devices")
            .setContentIntent(open)
            .setOngoing(true)
            .build());
    try {
      error = "";
      session = "";
      Files.deleteIfExists(sessionFile().toPath());
      addresses();
      File base = new File(getNoBackupFilesDir(), "MAX Share");
      WifiManager wifi = (WifiManager) getApplicationContext().getSystemService(WIFI_SERVICE);
      multicast = wifi.createMulticastLock("MAXShare:discovery");
      multicast.acquire();
      wake =
          getSystemService(PowerManager.class)
              .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "MAXShare:server");
      wake.acquire();
      File log = new File(getFilesDir(), "engine.log");
      Files.deleteIfExists(new File(getFilesDir(), "wifi-active").toPath());
      activityObserver = new FileObserver(getFilesDir(), FileObserver.CREATE | FileObserver.DELETE) {
        public void onEvent(int event, String path) {
          if ("wifi-active".equals(path)) handler.post(Hub.this::updateLock);
        }
      };
      activityObserver.startWatching();
      engine =
          new ProcessBuilder(
                  new File(getApplicationInfo().nativeLibraryDir, "libmaxshare.so").toString(),
                  "-state",
                  getFilesDir().toString(),
                  "-files",
                  base.toString(),
                  "-name",
                  Build.MODEL,
                  "-headless")
              .redirectErrorStream(true)
              .redirectOutput(log)
              .start();
      handler.post(monitor);
    } catch (Exception e) {
      error = e.toString();
      stopSelf();
    }
    return START_STICKY;
  }

  public IBinder onBind(Intent i) {
    return null;
  }

  public void onDestroy() {
    if (activityObserver != null) activityObserver.stopWatching();
    handler.removeCallbacks(monitor);
    if (engine != null) {
      engine.destroy();
      try {
        if (!engine.waitFor(1500, TimeUnit.MILLISECONDS)) engine.destroyForcibly();
      } catch (InterruptedException ignored) {
        engine.destroyForcibly();
      }
      engine = null;
    }
    updateLock();
    if (multicast != null && multicast.isHeld()) multicast.release();
    if (wake != null && wake.isHeld()) wake.release();
    session = "";
    super.onDestroy();
  }
}
