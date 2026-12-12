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
import org.json.JSONObject;

public class Main extends Activity {
  DirectLink direct;
  WebView web;
  Handler h = new Handler(Looper.getMainLooper());
  String origin = "", pending = "";
  WifiManager.LocalOnlyHotspotReservation hotspot;
  WifiP2pManager p2p;
  WifiP2pManager.Channel channel;

  void note(String s) {
    Toast.makeText(this, s, Toast.LENGTH_LONG).show();
  }

  public void onCreate(Bundle b) {
    super.onCreate(b);
    direct=new DirectLink(this);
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
    web = new WebView(this);
    web.setOnApplyWindowInsetsListener(
        (v, w) -> {
          android.graphics.Insets pad = w.getInsets(WindowInsets.Type.systemBars());
          v.setPadding(pad.left, pad.top, pad.right, pad.bottom);
          return w;
        });
    setContentView(web);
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
        },
        "MaxDevice");
    web.loadUrl(url);
  }

  void perform(String s) {
    try {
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
                dialog("Join this hotspot", cfg.getSsid() + "\nPassword: " + cfg.getPassphrase());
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
    if(code==73){direct.authorized(rs.length>0&&rs[0]==0);return;}
    if (code == 2 && rs.length > 0) {
      if (rs[0] == 0) perform(pending);
      else note("Permission is required for this action");
    }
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
    if (req >= 40 && req <= 42) {
      if (!Environment.isExternalStorageManager()) {
        note("Allow all files access to list files in shared storage.");
      } else if (req != 40) {
        perform(req == 41 ? "folder-share" : "folder-inbox");
      } else {
        note("Storage access enabled");
      }
      return;
    }
    if (res != RESULT_OK || data == null || web == null) return;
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
    h.removeCallbacksAndMessages(null);
    if (hotspot != null) hotspot.close();
    if (web != null) web.destroy();
    super.onDestroy();
  }
}
