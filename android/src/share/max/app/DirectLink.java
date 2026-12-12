package share.max.app;

import android.Manifest;

import android.content.pm.PackageManager;
import android.net.*;
import android.net.wifi.WifiNetworkSpecifier;
import android.net.wifi.p2p.*;
import android.os.*;
import android.widget.Toast;
import java.io.*;
import java.net.*;
import java.nio.file.*;
import java.util.concurrent.*;
import org.json.JSONObject;

/** Activity-owned approval flow; the transfer engine only sees a loopback tunnel
 * whose upstream socket belongs to the Network Android returned for this SSID. */
final class DirectLink {
 final Main activity;
 final Handler handler=new Handler(Looper.getMainLooper());
 final ConnectivityManager cm;
 final WifiP2pManager wifi;
 WifiP2pManager.Channel channel;
 ConnectivityManager.NetworkCallback callback;
 ServerSocket listener;
 boolean ownsGroup,stopped;
 String current="";
 JSONObject waiting;
 DirectLink(Main a){activity=a;cm=a.getSystemService(ConnectivityManager.class);wifi=a.getSystemService(WifiP2pManager.class);handler.post(poll);}
 final Runnable poll=new Runnable(){public void run(){
  if(stopped)return;
  File file=new File(activity.getFilesDir(),"hotspot-request");
  try{if(file.isFile()){
    JSONObject plan=new JSONObject(new String(Files.readAllBytes(file.toPath()),"UTF-8"));
    Files.deleteIfExists(file.toPath());start(plan);
  }}catch(Exception e){result(current,0,e.toString());}
  handler.postDelayed(this,400);
 }};
 void result(String id,int proxy,String error){if(!id.equals(current)||stopped)return;try{
  File file=new File(activity.getFilesDir(),"hotspot-result");File tmp=new File(activity.getFilesDir(),"hotspot-result.tmp");
  JSONObject obj=new JSONObject().put("Nonce",id).put("Proxy",proxy).put("Error",error);
  Files.write(tmp.toPath(),obj.toString().getBytes("UTF-8"));Files.move(tmp.toPath(),file.toPath(),StandardCopyOption.REPLACE_EXISTING);
  if(!error.isEmpty())Toast.makeText(activity,error,Toast.LENGTH_LONG).show();
 }catch(Exception ignored){}}
 void start(JSONObject p){String id=p.optString("Nonce");current=id;waiting=p;
  String perm=Build.VERSION.SDK_INT>=33?Manifest.permission.NEARBY_WIFI_DEVICES:Manifest.permission.ACCESS_FINE_LOCATION;
  if(activity.checkSelfPermission(perm)!=PackageManager.PERMISSION_GRANTED){activity.requestPermissions(new String[]{perm},73);return;}
  authorized(true);
 }
 void authorized(boolean allowed){JSONObject p=waiting;waiting=null;if(p==null)return;String id=current;
  if(!allowed){result(id,0,"Nearby Wi-Fi permission required");return;}
  Runnable next=()->{if(!id.equals(current)||stopped)return;try{if(p.optBoolean("Host"))host(p,id);else join(p,id);}catch(Exception e){result(id,0,e.toString());}};
  clearClient();if(ownsGroup&&channel!=null){ownsGroup=false;wifi.removeGroup(channel,new WifiP2pManager.ActionListener(){public void onSuccess(){next.run();}public void onFailure(int reason){next.run();}});}else next.run();
 }
 void host(JSONObject p,String id)throws Exception{
  if(wifi==null)throw new IOException("Wi-Fi Direct unavailable");channel=wifi.initialize(activity,activity.getMainLooper(),()->result(id,0,"Wi-Fi Direct channel closed"));
  WifiP2pConfig cfg=new WifiP2pConfig.Builder().setNetworkName(p.getString("SSID")).setPassphrase(p.getString("Password")).setGroupOperatingBand(WifiP2pConfig.GROUP_OWNER_BAND_5GHZ).build();
  wifi.createGroup(channel,cfg,new WifiP2pManager.ActionListener(){
   public void onSuccess(){if(id.equals(current)){ownsGroup=true;result(id,0,"");}}
   public void onFailure(int reason){
    if(!id.equals(current)||stopped)return;
    try{
     WifiP2pConfig fallback=new WifiP2pConfig.Builder().setNetworkName(p.getString("SSID")).setPassphrase(p.getString("Password")).build();
     wifi.createGroup(channel,fallback,new WifiP2pManager.ActionListener(){
      public void onSuccess(){if(id.equals(current)){ownsGroup=true;result(id,0,"");}}
      public void onFailure(int code){result(id,0,"Hotspot unavailable ("+code+"). Stop other hotspots or use LAN.");}
     });
    }catch(Exception e){result(id,0,"Hotspot unavailable. Try LAN.");}
   }
  });
 }
 void join(JSONObject p,String id)throws Exception{join(p,id,0);}
 void join(JSONObject p,String id,int retry)throws Exception{
  WifiNetworkSpecifier spec=new WifiNetworkSpecifier.Builder().setSsid(p.getString("SSID")).setWpa2Passphrase(p.getString("Password")).build();
  int port=p.getInt("Port");
  callback=new ConnectivityManager.NetworkCallback(){
   public void onLinkPropertiesChanged(Network network,LinkProperties links){handler.post(()->{
    if(!id.equals(current)||listener!=null||stopped)return;InetAddress gateway=links.getDhcpServerAddress();
    if(gateway==null)for(RouteInfo route:links.getRoutes())if(route.hasGateway()&&route.getGateway() instanceof Inet4Address){gateway=route.getGateway();break;}
    if(gateway==null)return;
    try{startProxy(id,network,gateway,port);}catch(IOException e){result(id,0,e.toString());}
   });}
   public void onUnavailable(){handler.post(()->result(id,0,"Wi-Fi connection declined or hotspot unavailable"));}
   public void onLost(Network n){handler.post(()->{
    if(!id.equals(current)||callback!=this||stopped)return;
    clearClient();
    if(retry>=3){result(id,0,"Hotspot disconnected. Reopen Receive to reconnect.");return;}
    Toast.makeText(activity,"Reconnecting to MAX Share…",Toast.LENGTH_SHORT).show();
    handler.postDelayed(()->{
     if(stopped||!id.equals(current))return;
     try{join(p,id,retry+1);}catch(Exception e){result(id,0,"Could not rejoin hotspot");}
    },1500L<<retry);
   });}
  };
  cm.requestNetwork(new NetworkRequest.Builder().addTransportType(NetworkCapabilities.TRANSPORT_WIFI).removeCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET).setNetworkSpecifier(spec).build(),callback,85000);
 }
 void startProxy(String id,Network network,InetAddress gateway,int port)throws IOException{
  ServerSocket server=new ServerSocket(0,12,InetAddress.getByName("127.0.0.1"));listener=server;
  Semaphore slots=new Semaphore(16);
  new Thread(()->{while(!server.isClosed()){try{Socket downstream=server.accept();if(!slots.tryAcquire()){downstream.close();continue;}
   new Thread(()->{try(Socket local=downstream;Socket remote=network.getSocketFactory().createSocket()){
    remote.connect(new InetSocketAddress(gateway,port),5000);remote.setTcpNoDelay(true);local.setTcpNoDelay(true);
    new Thread(()->pump(local,remote)).start();pump(remote,local);
   }catch(IOException ignored){}finally{slots.release();}}).start();
  }catch(IOException e){break;}}},"MAX-hotspot-tunnel").start();
  result(id,server.getLocalPort(),"");
 }
 static void pump(Socket from,Socket to){try{byte[] buf=new byte[65536];InputStream in=from.getInputStream();OutputStream out=to.getOutputStream();int n;while((n=in.read(buf))!=-1)out.write(buf,0,n);to.shutdownOutput();}catch(IOException e){try{to.close();}catch(IOException ignored){}}}
 void closeListener(){if(listener!=null){try{listener.close();}catch(IOException ignored){}listener=null;}}
 void clearClient(){closeListener();if(callback!=null){try{cm.unregisterNetworkCallback(callback);}catch(Exception ignored){}callback=null;}}
 void disconnect(){current="";waiting=null;clearClient();if(ownsGroup&&channel!=null)wifi.removeGroup(channel,null);ownsGroup=false;}
 void close(){stopped=true;handler.removeCallbacks(poll);disconnect();}
}
