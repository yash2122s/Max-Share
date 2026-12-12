package share.max.app;

import android.Manifest;
import android.app.*;
import android.content.*;
import android.content.pm.PackageManager;
import android.net.*;
import android.net.wifi.*;
import android.net.wifi.p2p.*;
import android.os.*;
import android.provider.*;
import android.view.WindowInsets;
import android.webkit.*;
import android.widget.*;
import java.util.*;
import org.json.*;

public class Main extends Activity {
  DirectLink direct;
  StorageBridge storage;
  WebView web;
  Handler h = new Handler(Looper.getMainLooper());
  String origin = "", pending = "";
  WifiManager.LocalOnlyHotspotReservation hotspot;
  WifiP2pManager p2p;
  WifiP2pManager.Channel channel;
  boolean ownsP2pGroup;

  void note(String s) {
    Toast.makeText(this, s, Toast.LENGTH_LONG).show();
  }

  public void onCreate(Bundle b) {
    super.onCreate(b);
    direct = new DirectLink(this);
    storage = new StorageBridge(this);
    TextView status = new TextView(this);
    status.setGravity(17);
    status.setText("Starting MAX Share…");
    setContentView(status);
    if (!Hub.error.isEmpty()) Hub.error = "";
    startForegroundService(new Intent(this, Hub.class));
    if (Build.VERSION.SDK_INT >= 33
        && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS)
            != PackageManager.PERMISSION_GRANTED)
      requestPermissions(new String[] {Manifest.permission.POST_NOTIFICATIONS}, 1);
    Runnable poll =
        new Runnable() {
          public void run() {
            if (isFinishing() || isDestroyed()) return;
            if (!Hub.error.isEmpty()) {
              status.setText(Hub.error + "\n\nTap to retry.");
              status.setOnClickListener(
                  v -> {
                    status.setOnClickListener(null);
                    status.setText("Starting MAX Share…");
                    Hub.error = "";
                    startForegroundService(new Intent(Main.this, Hub.class));
                    h.postDelayed(this, 250);
                  });
              return;
            }
            if (Hub.session.isEmpty()) {
              h.postDelayed(this, 180);
              return;
            }
            open(Hub.session);
          }
        };
    h.postDelayed(poll, 250);
  }

  void open(String url) {
    Uri u = Uri.parse(url);
    if (!"127.0.0.1".equals(u.getHost()) || u.getPort() < 1) return;
    origin = "http://" + u.getAuthority();
    FrameLayout root = new FrameLayout(this);
    web = new WebView(this);
    root.addView(
        web,
        new FrameLayout.LayoutParams(
            FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));
    root.setOnApplyWindowInsetsListener(
        (v, w) -> {
          android.graphics.Insets pad = w.getInsets(WindowInsets.Type.systemBars());
          v.setPadding(pad.left, pad.top, pad.right, pad.bottom);
          return w;
        });
    setContentView(root);
    web.getSettings().setJavaScriptEnabled(true);
    web.getSettings().setDomStorageEnabled(true);
    web.getSettings().setAllowFileAccess(false);
    web.getSettings().setAllowContentAccess(false);
    web.setWebChromeClient(new WebChromeClient());
    web.setWebViewClient(
        new WebViewClient() {
          public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest r) {
            return true;
          }

          public WebResourceResponse shouldInterceptRequest(WebView v, WebResourceRequest r) {
            Uri q = r.getUrl();
            if (!origin.equals(q.getScheme() + "://" + q.getAuthority()))
              return new WebResourceResponse("text/plain", "UTF-8", null);
            return null;
          }
        });
    web.addJavascriptInterface(
        new Object() {
          @JavascriptInterface
          public void action(String s) {
            runOnUiThread(() -> perform(s));
          }

          @JavascriptInterface
          public String status() {
            return nativeStatusJson();
          }

          @JavascriptInterface
          public String browse(String path, String category, String query, String sort) {
            try {
              return storage.browse(path, category, query, sort).toString();
            } catch (Exception e) {
              return "{\"items\":[],\"error\":" + JSONObject.quote(e.toString()) + "}";
            }
          }
        },
        "MaxDevice");
    web.loadUrl(url);
  }

  String nativeStatusJson() {
    try {
      WifiManager wifi = (WifiManager) getApplicationContext().getSystemService(WIFI_SERVICE);
      PowerManager pm = getSystemService(PowerManager.class);
      String nearbyPerm =
          Build.VERSION.SDK_INT >= 33
              ? Manifest.permission.NEARBY_WIFI_DEVICES
              : Manifest.permission.ACCESS_FINE_LOCATION;
      boolean notifyOk =
          Build.VERSION.SDK_INT < 33
              || checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS)
                  == PackageManager.PERMISSION_GRANTED;
      JSONObject st = storage.getStorageStatus();
      st.put("wifiEnabled", wifi != null && wifi.isWifiEnabled());
      st.put("nearbyGranted", checkSelfPermission(nearbyPerm) == PackageManager.PERMISSION_GRANTED);
      st.put("notificationsGranted", notifyOk);
      st.put(
          "batteryExempt", pm != null && pm.isIgnoringBatteryOptimizations(getPackageName()));
      st.put("sdk", Build.VERSION.SDK_INT);
      st.put("model", Build.MODEL);
      return st.toString();
    } catch (Exception e) {
      return "{\"error\":" + JSONObject.quote(e.toString()) + "}";
    }
  }

  void emitJs(String call) {
    if (web != null) runOnUiThread(() -> web.evaluateJavascript(call, null));
  }

  void perform(String s) {
    try {
      if (s.equals("wifi-panel")) {
        try {
          startActivityForResult(new Intent(Settings.Panel.ACTION_WIFI), 45);
        } catch (Exception e) {
          startActivityForResult(new Intent(Settings.ACTION_WIFI_SETTINGS), 45);
        }
        return;
      }
      if (s.equals("perm-notify")) {
        if (Build.VERSION.SDK_INT >= 33
            && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS)
                != PackageManager.PERMISSION_GRANTED) {
          requestPermissions(new String[] {Manifest.permission.POST_NOTIFICATIONS}, 74);
        } else {
          emitJs("window.onNativeStatus&&window.onNativeStatus()");
        }
        return;
      }
      if (s.equals("perm-nearby")) {
        String perm =
            Build.VERSION.SDK_INT >= 33
                ? Manifest.permission.NEARBY_WIFI_DEVICES
                : Manifest.permission.ACCESS_FINE_LOCATION;
        if (checkSelfPermission(perm) != PackageManager.PERMISSION_GRANTED) {
          requestPermissions(new String[] {perm}, 74);
        } else {
          emitJs("window.onNativeStatus&&window.onNativeStatus()");
        }
        return;
      }
      if (s.equals("perm-battery")) {
        try {
          startActivityForResult(
              new Intent(
                  Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS,
                  Uri.parse("package:" + getPackageName())),
              46);
        } catch (Exception e) {
          startActivityForResult(new Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS), 46);
        }
        return;
      }
      if (s.equals("saf-tree")) {
        Intent i = new Intent(Intent.ACTION_OPEN_DOCUMENT_TREE);
        i.addFlags(
            Intent.FLAG_GRANT_READ_URI_PERMISSION
                | Intent.FLAG_GRANT_PERSISTABLE_URI_PERMISSION);
        startActivityForResult(i, 22);
        return;
      }
      if (s.equals("saf-files")) {
        Intent i = new Intent(Intent.ACTION_OPEN_DOCUMENT);
        i.addCategory(Intent.CATEGORY_OPENABLE);
        i.setType("*/*");
        i.putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true);
        i.addFlags(
            Intent.FLAG_GRANT_READ_URI_PERMISSION
                | Intent.FLAG_GRANT_PERSISTABLE_URI_PERMISSION);
        startActivityForResult(i, 23);
        return;
      }
      if (s.equals("receive-stop")) {
        if (hotspot != null) {
          hotspot.close();
          hotspot = null;
        }
        if (ownsP2pGroup && p2p != null && channel != null) {
          ownsP2pGroup = false;
          p2p.removeGroup(channel, null);
        }
        return;
      }
      if (s.equals("receive-start")) {
        String perm =
            Build.VERSION.SDK_INT >= 33
                ? Manifest.permission.NEARBY_WIFI_DEVICES
                : Manifest.permission.ACCESS_FINE_LOCATION;
        if (!permission(perm, s)) return;
        startReceiverGroup();
        return;
      }
      if (s.equals("stop-scan")) {
        if (p2p != null && channel != null) p2p.stopPeerDiscovery(channel, null);
        return;
      }
      if (s.equals("scan-direct")) {
        String perm =
            Build.VERSION.SDK_INT >= 33
                ? Manifest.permission.NEARBY_WIFI_DEVICES
                : Manifest.permission.ACCESS_FINE_LOCATION;
        if (!permission(perm, s)) return;
        discoverDirectPeers();
        return;
      }
      if (s.startsWith("join-direct:")) {
        String mac = s.substring("join-direct:".length());
        p2p = (WifiP2pManager) getSystemService(WIFI_P2P_SERVICE);
        if (p2p == null) return;
        if (channel == null) channel = p2p.initialize(this, getMainLooper(), () -> channel = null);
        WifiP2pConfig c = new WifiP2pConfig();
        c.deviceAddress = mac;
        p2p.connect(
            channel,
            c,
            listener(
                () ->
                    emitJs(
                        "window.onDirectConnected&&window.onDirectConnected("
                            + JSONObject.quote(mac)
                            + ")")));
        return;
      }
      if (s.equals("boot")) {
        boolean enabled = !getSharedPreferences("service", 0).getBoolean("boot", false);
        getSharedPreferences("service", 0).edit().putBoolean("boot", enabled).apply();
        note(enabled ? "Tablet server will start after reboot" : "Start after reboot disabled");
        return;
      }
      if (s.equals("stop")) {
        stopService(new Intent(this, Hub.class));
        finish();
        return;
      }
      if (s.equals("access")) {
        storageSettings(40);
        return;
      }
      if (s.equals("folder-share") || s.equals("folder-inbox")) {
        if (!Environment.isExternalStorageManager()) {
          storageSettings(s.equals("folder-share") ? 41 : 42);
          return;
        }
        startActivityForResult(
            new Intent(Intent.ACTION_OPEN_DOCUMENT_TREE), s.equals("folder-share") ? 20 : 21);
        return;
      }
      if (s.equals("scan")) {
        if (permission(Manifest.permission.CAMERA, s))
          startActivityForResult(new Intent(this, Scanner.class), 9);
        return;
      }
      String perm =
          Build.VERSION.SDK_INT >= 33
              ? Manifest.permission.NEARBY_WIFI_DEVICES
              : Manifest.permission.ACCESS_FINE_LOCATION;
      if (!permission(perm, s)) return;
      if (s.equals("hotspot")) {
        if (hotspot != null) {
          hotspot.close();
          hotspot = null;
          note("Hotspot stopped");
          return;
        }
        WifiManager wifi = (WifiManager) getApplicationContext().getSystemService(WIFI_SERVICE);
        wifi.startLocalOnlyHotspot(
            new WifiManager.LocalOnlyHotspotCallback() {
              public void onStarted(WifiManager.LocalOnlyHotspotReservation r) {
                hotspot = r;
                SoftApConfiguration cfg = r.getSoftApConfiguration();
                dialog("Join this hotspot", readHotspotSsid(cfg) + "\nPassword: " + cfg.getPassphrase());
              }

              public void onStopped() {
                hotspot = null;
              }

              public void onFailed(int reason) {
                note("Hotspot unavailable (" + reason + ")");
              }
            },
            h);
        return;
      }
      p2p = (WifiP2pManager) getSystemService(WIFI_P2P_SERVICE);
      if (p2p == null) {
        note("Wi-Fi Direct unavailable");
        return;
      }
      if (channel == null) channel = p2p.initialize(this, getMainLooper(), () -> channel = null);
      if (s.equals("direct")) {
        p2p.createGroup(
            channel,
            listener(
                () ->
                    p2p.requestGroupInfo(
                        channel,
                        g -> {
                          if (g != null)
                            dialog(
                                "Wi-Fi Direct group",
                                g.getNetworkName() + "\nPassword: " + g.getPassphrase());
                        })));
        return;
      }
      if (s.equals("join"))
        p2p.discoverPeers(
            channel,
            listener(
                () -> {
                  note("Searching for Wi-Fi Direct devices…");
                  h.postDelayed(
                      () ->
                          p2p.requestPeers(
                              channel,
                              ls -> {
                                List<WifiP2pDevice> ds = new ArrayList<>(ls.getDeviceList());
                                String[] names = new String[ds.size()];
                                for (int i = 0; i < names.length; i++)
                                  names[i] = ds.get(i).deviceName;
                                if (ds.isEmpty()) {
                                  note(
                                      "No Direct peers found. Enable Wi-Fi Direct on the other"
                                          + " device and retry.");
                                  return;
                                }
                                new AlertDialog.Builder(this)
                                    .setTitle("Connect to device")
                                    .setItems(
                                        names,
                                        (d, i) -> {
                                          WifiP2pConfig c = new WifiP2pConfig();
                                          c.deviceAddress = ds.get(i).deviceAddress;
                                          p2p.connect(
                                              channel,
                                              c,
                                              listener(() -> note("Connection requested")));
                                        })
                                    .show();
                              }),
                      4000);
                }));
    } catch (Exception e) {
      note(e.toString());
    }
  }

  boolean permission(String p, String s) {
    if (checkSelfPermission(p) == PackageManager.PERMISSION_GRANTED) return true;
    pending = s;
    requestPermissions(new String[] {p}, 2);
    return false;
  }

  public void onRequestPermissionsResult(int code, String[] ps, int[] rs) {
    super.onRequestPermissionsResult(code, ps, rs);
    if (code == 73) {
      direct.authorized(rs.length > 0 && rs[0] == 0);
      return;
    }
    if (code == 74) {
      emitJs("window.onNativeStatus&&window.onNativeStatus()");
      return;
    }
    if (code == 2 && rs.length > 0) {
      if (rs[0] == 0) perform(pending);
      else {
        note("Permission is required for this action");
        emitJs("window.onNativeStatus&&window.onNativeStatus()");
      }
    }
  }

  void startReceiverGroup() {
    p2p = (WifiP2pManager) getSystemService(WIFI_P2P_SERVICE);
    if (p2p != null) {
      if (channel == null) channel = p2p.initialize(this, getMainLooper(), () -> channel = null);
      String nonce = UUID.randomUUID().toString().replace("-", "").substring(0, 8);
      String pass = UUID.randomUUID().toString().replace("-", "").substring(0, 16);
      WifiP2pConfig cfg =
          new WifiP2pConfig.Builder()
              .setNetworkName("DIRECT-MS-" + nonce)
              .setPassphrase(pass)
              .setGroupOperatingBand(WifiP2pConfig.GROUP_OWNER_BAND_5GHZ)
              .build();
      p2p.createGroup(
          channel,
          new WifiP2pManager.ActionListener() {
            public void onSuccess() {
              ownsP2pGroup = true;
              p2p.requestGroupInfo(
                  channel,
                  g -> {
                    if (g != null) {
                      int freq = g.getFrequency();
                      String band = freq >= 5000 ? "5 GHz" : (freq > 0 ? "2.4 GHz" : "Auto");
                      emitReceiveReady(
                          band + " Wi-Fi Direct", band, g.getNetworkName(), g.getPassphrase(), "");
                    } else {
                      emitReceiveReady("Wi-Fi Direct", "Auto", cfg.getNetworkName(), pass, "");
                    }
                  });
            }

            public void onFailure(int reason) {
              startLocalHotspotFallback();
            }
          });
      return;
    }
    startLocalHotspotFallback();
  }

  void startLocalHotspotFallback() {
    if (hotspot != null) {
      hotspot.close();
      hotspot = null;
    }
    WifiManager wifi = (WifiManager) getApplicationContext().getSystemService(WIFI_SERVICE);
    if (wifi == null) {
      emitReceiveReady("LAN", "Existing Wi-Fi", "", "", "Hotspot unavailable");
      return;
    }
    wifi.startLocalOnlyHotspot(
        new WifiManager.LocalOnlyHotspotCallback() {
          public void onStarted(WifiManager.LocalOnlyHotspotReservation r) {
            hotspot = r;
            SoftApConfiguration cfg = r.getSoftApConfiguration();
            String band = readHotspotBand(cfg);
            String ssid = readHotspotSsid(cfg);
            emitReceiveReady(band + " Hotspot", band, ssid, cfg.getPassphrase(), "");
          }

          public void onStopped() {
            hotspot = null;
          }

          public void onFailed(int reason) {
            emitReceiveReady(
                "LAN", "Existing Wi-Fi", "", "", "Hotspot unavailable (" + reason + ")");
          }
        },
        h);
  }

  static String readHotspotBand(SoftApConfiguration cfg) {
    try {
      Object val = cfg.getClass().getMethod("getBand").invoke(cfg);
      if (val instanceof Integer) {
        int b = ((Integer) val).intValue();
        // SoftApConfiguration constants: BAND_2GHZ=1, BAND_5GHZ=2, BAND_6GHZ=4
        if ((b & 4) != 0 && (b & 1) == 0) return "6 GHz";
        if ((b & 2) != 0 && (b & 1) == 0) return "5 GHz";
        if ((b & 1) != 0) return "2.4 GHz";
      }
    } catch (Exception ignored) {
    }
    return "2.4 GHz";
  }

  @SuppressWarnings("deprecation")
  static String readHotspotSsid(SoftApConfiguration cfg) {
    String s = cfg.getSsid();
    return s == null ? "" : s;
  }

  void emitReceiveReady(String mode, String band, String ssid, String pass, String err) {
    try {
      JSONObject o =
          new JSONObject()
              .put("mode", mode)
              .put("band", band)
              .put("ssid", ssid == null ? "" : ssid)
              .put("pass", pass == null ? "" : pass)
              .put("error", err == null ? "" : err);
      emitJs("window.onReceiveReady&&window.onReceiveReady(" + o.toString() + ")");
    } catch (Exception ignored) {
    }
  }

  void discoverDirectPeers() {
    p2p = (WifiP2pManager) getSystemService(WIFI_P2P_SERVICE);
    if (p2p == null) {
      emitJs("window.onDirectPeers&&window.onDirectPeers([])");
      return;
    }
    if (channel == null) channel = p2p.initialize(this, getMainLooper(), () -> channel = null);
    p2p.discoverPeers(
        channel,
        new WifiP2pManager.ActionListener() {
          public void onSuccess() {
            h.postDelayed(
                () ->
                    p2p.requestPeers(
                        channel,
                        ls -> {
                          if (channel != null) p2p.stopPeerDiscovery(channel, null);
                          JSONArray arr = new JSONArray();
                          for (WifiP2pDevice d : ls.getDeviceList()) {
                            try {
                              arr.put(
                                  new JSONObject()
                                      .put("name", d.deviceName)
                                      .put("mac", d.deviceAddress)
                                      .put("status", d.status));
                            } catch (Exception ignored) {
                            }
                          }
                          emitJs(
                              "window.onDirectPeers&&window.onDirectPeers(" + arr.toString() + ")");
                        }),
                2200);
          }

          public void onFailure(int reason) {
            emitJs("window.onDirectPeers&&window.onDirectPeers([])");
          }
        });
  }

  WifiP2pManager.ActionListener listener(Runnable done) {
    return new WifiP2pManager.ActionListener() {
      public void onSuccess() {
        done.run();
      }

      public void onFailure(int n) {
        note("Wi-Fi Direct unavailable (" + n + ")");
      }
    };
  }

  void dialog(String title, String content) {
    new AlertDialog.Builder(this)
        .setTitle(title)
        .setMessage(content)
        .setPositiveButton("Done", null)
        .show();
  }

  void storageSettings(int request) {
    try {
      startActivityForResult(new Intent(Settings.ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION,
          Uri.parse("package:" + getPackageName())), request);
    } catch (ActivityNotFoundException unavailable) {
      startActivityForResult(new Intent(Settings.ACTION_MANAGE_ALL_FILES_ACCESS_PERMISSION), request);
    }
  }

  protected void onActivityResult(int req, int res, Intent data) {
    super.onActivityResult(req, res, data);
    if (req >= 40 && req <= 46) {
      emitJs("window.onNativeStatus&&window.onNativeStatus()");
      if (req >= 40 && req <= 42) {
        if (!Environment.isExternalStorageManager()) {
          note("Allow all files access to list files in shared storage.");
        } else if (req != 40) {
          perform(req == 41 ? "folder-share" : "folder-inbox");
        } else {
          note("Storage access enabled");
        }
      }
      return;
    }
    if (res != RESULT_OK || data == null || web == null) return;
    if (req == 22) {
      Uri u = data.getData();
      if (u != null) {
        try {
          getContentResolver()
              .takePersistableUriPermission(u, Intent.FLAG_GRANT_READ_URI_PERMISSION);
        } catch (Exception ignored) {
        }
        emitJs("window.onNativeStatus&&window.onNativeStatus()");
      }
      return;
    }
    if (req == 23) {
      JSONArray picked = new JSONArray();
      if (data.getClipData() != null) {
        ClipData cd = data.getClipData();
        for (int i = 0; i < cd.getItemCount(); i++) {
          Uri u = cd.getItemAt(i).getUri();
          if (u != null) {
            try {
              getContentResolver()
                  .takePersistableUriPermission(u, Intent.FLAG_GRANT_READ_URI_PERMISSION);
            } catch (Exception ignored) {
            }
            picked.put(u.toString());
          }
        }
      } else if (data.getData() != null) {
        Uri u = data.getData();
        try {
          getContentResolver()
              .takePersistableUriPermission(u, Intent.FLAG_GRANT_READ_URI_PERMISSION);
        } catch (Exception ignored) {
        }
        picked.put(u.toString());
      }
      emitJs("window.onFilesPicked&&window.onFilesPicked(" + picked.toString() + ")");
      return;
    }
    if (req == 9) {
      web.evaluateJavascript(
          "window.scanned(" + JSONObject.quote(data.getStringExtra("code")) + ")", null);
      return;
    }
    if (req == 20 || req == 21) {
      Uri u = data.getData();
      if (u == null || !"com.android.externalstorage.documents".equals(u.getAuthority())) {
        note("Choose a directly mounted storage volume");
        return;
      }
      String[] parts = DocumentsContract.getTreeDocumentId(u).split(":", 2);
      String base =
          parts[0].equalsIgnoreCase("primary")
              ? Environment.getExternalStorageDirectory().getAbsolutePath()
              : "/storage/" + parts[0];
      String path = base + "/" + (parts.length > 1 ? parts[1] : "");
      web.evaluateJavascript(
          "window.folderChosen("
              + JSONObject.quote(req == 20 ? "share" : "inbox")
              + ","
              + JSONObject.quote(path)
              + ")",
          null);
    }
  }

  protected void onDestroy() {
    direct.close();
    if (storage != null) storage.close();
    h.removeCallbacksAndMessages(null);
    if (hotspot != null) hotspot.close();
    if (ownsP2pGroup && p2p != null && channel != null) p2p.removeGroup(channel, null);
    if (web != null) web.destroy();
    super.onDestroy();
  }
}
