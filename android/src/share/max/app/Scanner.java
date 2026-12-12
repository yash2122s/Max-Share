package share.max.app;

import android.app.*;
import android.content.Intent;
import android.hardware.Camera;
import android.os.Bundle;
import android.view.*;
import android.widget.Toast;
import com.google.zxing.*;
import com.google.zxing.common.HybridBinarizer;
import com.google.zxing.qrcode.QRCodeReader;

@SuppressWarnings("deprecation")
public class Scanner extends Activity implements SurfaceHolder.Callback, Camera.PreviewCallback {
  Camera cam;
  final QRCodeReader decoder = new QRCodeReader();

  public void onCreate(Bundle b) {
    super.onCreate(b);
    SurfaceView preview = new SurfaceView(this);
    preview.getHolder().addCallback(this);
    setContentView(preview);
  }

  public void surfaceCreated(SurfaceHolder h) {
    try {
      cam = Camera.open();
      Camera.Parameters p = cam.getParameters();
      if (p.getSupportedFocusModes().contains(Camera.Parameters.FOCUS_MODE_CONTINUOUS_PICTURE))
        p.setFocusMode(Camera.Parameters.FOCUS_MODE_CONTINUOUS_PICTURE);
      cam.setParameters(p);
      cam.setDisplayOrientation(90);
      cam.setPreviewDisplay(h);
      cam.setPreviewCallback(this);
      cam.startPreview();
    } catch (Exception e) {
      Toast.makeText(this, e.toString(), Toast.LENGTH_LONG).show();
      finish();
    }
  }

  public void surfaceChanged(SurfaceHolder h, int f, int w, int t) {}

  public void surfaceDestroyed(SurfaceHolder h) {
    if (cam != null) {
      cam.setPreviewCallback(null);
      cam.release();
      cam = null;
    }
  }

  public void onPreviewFrame(byte[] data, Camera c) {
    Camera.Size s = c.getParameters().getPreviewSize();
    try {
      LuminanceSource src =
          new PlanarYUVLuminanceSource(data, s.width, s.height, 0, 0, s.width, s.height, false);
      String v = decoder.decode(new BinaryBitmap(new HybridBinarizer(src))).getText();
      if (v.startsWith("maxshare:")) {
        c.setPreviewCallback(null);
        setResult(RESULT_OK, new Intent().putExtra("code", v));
        finish();
      }
    } catch (ReaderException ignored) {
    } finally {
      decoder.reset();
    }
  }
}
