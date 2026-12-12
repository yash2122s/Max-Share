package share.max.app;

import android.app.AlertDialog;
import android.bluetooth.*;
import android.content.*;
import android.os.Build;
import java.io.*;
import java.util.*;
import java.util.concurrent.*;
import org.json.JSONObject;

// Secure RFCOMM carries only the single-use invitation. File data stays on TLS/Wi-Fi.
final class Nearby {
  static final UUID SERVICE = UUID.fromString("ef33fb2f-db03-4a81-81bc-6a8449b6168b");
  final Main app;
  final BluetoothAdapter radio;
  volatile BluetoothServerSocket server;
  volatile BluetoothSocket socket;
  volatile int epoch;
  boolean registered;
  String pending;
  final Map<String,BluetoothDevice> devices = new LinkedHashMap<>();

  Nearby(Main a) {
    app=a;
    BluetoothManager manager=a.getSystemService(BluetoothManager.class);
    radio=manager==null ? null : manager.getAdapter();
  }

  void stop() {
    epoch++;
    pending=null;
    if(registered){
      app.unregisterReceiver(found);
      registered=false;
      try { radio.cancelDiscovery(); } catch(Exception ignored){}
    }
    close(server);close(socket);server=null;socket=null;
    devices.clear();
  }

  static void close(Closeable c){try{if(c!=null)c.close();}catch(IOException ignored){}}
  void status(String msg){app.emitJs("window.btStatus("+JSONObject.quote(msg)+")");}

  void start(String code) {
    stop();
    if(radio==null){status("Bluetooth unavailable. Use QR.");return;}
    String[] perms=Build.VERSION.SDK_INT>=31 ?
      new String[]{"android.permission.BLUETOOTH_SCAN","android.permission.BLUETOOTH_CONNECT","android.permission.BLUETOOTH_ADVERTISE"} :
      new String[]{"android.permission.ACCESS_FINE_LOCATION"};
    for(String p:perms)if(app.checkSelfPermission(p)!=0){
      pending=code;app.requestPermissions(perms,75);return;
    }
    if(!radio.isEnabled()){status("Turn on Bluetooth on both phones and retry.");return;}
    if(code.isEmpty()){scan();return;}
    if(!code.startsWith("maxshare:direct:"))return;
    int gen=epoch;
    try {
      BluetoothServerSocket srv=radio.listenUsingRfcommWithServiceRecord("MAX Share",SERVICE);
      server=srv;
      app.startActivity(new Intent(BluetoothAdapter.ACTION_REQUEST_DISCOVERABLE)
        .putExtra(BluetoothAdapter.EXTRA_DISCOVERABLE_DURATION,120));
      status("Waiting for a nearby sender. Approve only a phone you recognize.");
      new Thread(()->{
        try(BluetoothServerSocket listener=srv;BluetoothSocket conn=listener.accept(120000)){
          if(gen!=epoch)return;
          socket=conn;
          String name=conn.getRemoteDevice().getName();
          CountDownLatch answer=new CountDownLatch(1);
          boolean[] ok={false};
          app.runOnUiThread(()->{
            if(gen!=epoch||app.isFinishing())return;
            new AlertDialog.Builder(app).setTitle("Trust "+name+"?")
              .setMessage("Share hotspot access and allow this phone to browse your shared folder and send files?")
              .setPositiveButton("Trust",(d,i)->{ok[0]=true;answer.countDown();})
              .setNegativeButton("Reject",(d,i)->answer.countDown())
              .setOnCancelListener(d->answer.countDown()).show();
          });
          if(!answer.await(40,TimeUnit.SECONDS)||!ok[0]||gen!=epoch)return;
          DataOutputStream out=new DataOutputStream(conn.getOutputStream());
          out.writeUTF(code);out.flush();
          app.h.postDelayed(()->close(conn),5000);
          conn.getInputStream().read();
        }catch(Exception e){if(gen==epoch)status("Nearby session ended. Retry or use QR.");}
      },"MAX-invite").start();
    }catch(Exception e){stop();status("Cannot advertise. Use QR.");}
  }

  void add(BluetoothDevice d){
    if(d==null||d.getName()==null||devices.containsKey(d.getAddress()))return;
    devices.put(d.getAddress(),d);
    app.emitJs("window.btFound("+JSONObject.quote(d.getAddress())+","+JSONObject.quote(d.getName())+")");
  }
  final BroadcastReceiver found=new BroadcastReceiver(){
    public void onReceive(Context c,Intent i){
      if(BluetoothDevice.ACTION_FOUND.equals(i.getAction()))add((BluetoothDevice)i.getParcelableExtra(BluetoothDevice.EXTRA_DEVICE));
    }
  };
  void scan(){
    IntentFilter filter=new IntentFilter(BluetoothDevice.ACTION_FOUND);
    if(Build.VERSION.SDK_INT>=33)app.registerReceiver(found,filter,Context.RECEIVER_EXPORTED);
    else app.registerReceiver(found,filter);
    registered=true;
    for(BluetoothDevice d:radio.getBondedDevices())add(d);
    status(radio.startDiscovery()?"Nearby and paired Bluetooth devices. Select the phone running Receive.":"Scan unavailable. Try paired devices or QR.");
    int gen=epoch;
    app.h.postDelayed(()->{if(gen==epoch)status("Select the receiver or scan again.");},15000);
  }

  void connect(String addr){
    BluetoothDevice d=devices.get(addr);
    if(d==null)return;
    stop();
    int gen=epoch;
    status("Approve Bluetooth pairing on both phones, then allow Wi-Fi.");
    new Thread(()->{
      try(BluetoothSocket conn=d.createRfcommSocketToServiceRecord(SERVICE)){
        if(gen!=epoch)return;
        socket=conn;
        app.h.postDelayed(()->close(conn),75000);
        conn.connect();
        String code=new DataInputStream(conn.getInputStream()).readUTF();
        if(!code.startsWith("maxshare:direct:")||code.length()>300)throw new IOException();
        conn.getOutputStream().write(1);
        if(gen==epoch)app.emitJs("window.scanned("+JSONObject.quote(code)+")");
      }catch(Exception e){if(gen==epoch)status("Connection failed. Enable Nearby on receiver and retry, or scan QR.");}
    },"MAX-find").start();
  }
}
