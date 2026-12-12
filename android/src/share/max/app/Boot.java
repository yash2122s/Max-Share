package share.max.app;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;

public class Boot extends BroadcastReceiver {
  public void onReceive(Context context, Intent intent) {
    if (Intent.ACTION_BOOT_COMPLETED.equals(intent.getAction())
        && context.getSharedPreferences("service", 0).getBoolean("boot", false))
      context.startForegroundService(new Intent(context, Hub.class));
  }
}
