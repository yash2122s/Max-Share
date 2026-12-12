package share.max.app;

import android.content.*;
import android.database.Cursor;
import android.net.Uri;
import android.os.*;
import android.os.storage.*;
import android.provider.*;
import java.io.*;
import java.net.*;
import java.nio.ByteBuffer;
import java.nio.channels.FileChannel;
import java.nio.file.*;
import java.security.MessageDigest;
import java.util.*;
import org.json.*;

final class StorageBridge {
  final Context ctx;
  final String token = UUID.randomUUID().toString().replace("-", "");
  ServerSocket server;
  volatile boolean stopped;

  StorageBridge(Context c) {
    ctx = c.getApplicationContext();
    startServer();
  }

  void startServer() {
    new Thread(
            () -> {
              try {
                server = new ServerSocket(0, 16, InetAddress.getByName("127.0.0.1"));
                JSONObject info =
                    new JSONObject().put("port", server.getLocalPort()).put("token", token);
                Files.write(
                    new File(ctx.getFilesDir(), "storage-bridge").toPath(),
                    info.toString().getBytes("UTF-8"));
                while (!stopped && !server.isClosed()) {
                  Socket s = server.accept();
                  new Thread(() -> handleClient(s), "MAX-saf-worker").start();
                }
              } catch (IOException ignored) {
              }
            },
            "MAX-saf-bridge")
        .start();
  }

  void close() {
    stopped = true;
    if (server != null) {
      try {
        server.close();
      } catch (IOException ignored) {
      }
    }
  }

  void handleClient(Socket s) {
    try (Socket sock = s) {
      BufferedInputStream in = new BufferedInputStream(sock.getInputStream());
      OutputStream out = sock.getOutputStream();
      String reqLine = readLine(in);
      if (reqLine == null || reqLine.isEmpty()) return;
      String auth = "";
      String line;
      while ((line = readLine(in)) != null && !line.isEmpty()) {
        if (line.toLowerCase(Locale.US).startsWith("authorization:")) {
          auth = line.substring(14).trim();
        }
      }
      if (!("Bearer " + token).equals(auth)) {
        writeError(out, 403, "unauthorized");
        return;
      }
      String[] parts = reqLine.split(" ");
      if (parts.length < 2) {
        writeError(out, 400, "bad request");
        return;
      }
      URI u = URI.create("http://127.0.0.1" + parts[1]);
      Map<String, String> q = parseQuery(u.getRawQuery());
      String rawUri = q.get("uri");
      if (rawUri == null || rawUri.isEmpty()) {
        writeError(out, 400, "missing uri");
        return;
      }
      Uri target = resolveUri(Uri.parse(rawUri), q.get("rel"));
      if (target == null) {
        writeError(out, 404, "not found");
        return;
      }
      String path = u.getPath();
      if ("/meta".equals(path)) {
        DocInfo info = statUri(target);
        if (info == null) {
          writeError(out, 404, "unavailable");
          return;
        }
        JSONObject obj =
            new JSONObject()
                .put("Size", info.size)
                .put("Dir", info.dir)
                .put("Modified", info.modified * 1000000L)
                .put("name", info.name);
        writeJson(out, obj.toString());
      } else if ("/list".equals(path)) {
        JSONArray arr = listUriChildren(target);
        writeJson(out, arr.toString());
      } else if ("/hash".equals(path)) {
        String sum = hashUri(target);
        writeJson(out, JSONObject.quote(sum));
      } else if ("/read".equals(path)) {
        long offset = Long.parseLong(q.containsKey("offset") ? q.get("offset") : "0");
        long n = Long.parseLong(q.containsKey("n") ? q.get("n") : "0");
        streamUri(target, offset, n, out);
      } else {
        writeError(out, 404, "unknown route");
      }
    } catch (Exception e) {
      try {
        writeError(s.getOutputStream(), 500, e.getMessage() != null ? e.getMessage() : "io error");
      } catch (IOException ignored) {
      }
    }
  }

  static String readLine(InputStream in) throws IOException {
    ByteArrayOutputStream b = new ByteArrayOutputStream();
    int c;
    while ((c = in.read()) != -1) {
      if (c == '\n') break;
      if (c != '\r') b.write(c);
    }
    if (c == -1 && b.size() == 0) return null;
    return b.toString("UTF-8");
  }

  static Map<String, String> parseQuery(String raw) {
    Map<String, String> m = new HashMap<>();
    if (raw == null || raw.isEmpty()) return m;
    for (String pair : raw.split("&")) {
      int idx = pair.indexOf('=');
      if (idx > 0) {
        try {
          m.put(
              URLDecoder.decode(pair.substring(0, idx), "UTF-8"),
              URLDecoder.decode(pair.substring(idx + 1), "UTF-8"));
        } catch (UnsupportedEncodingException ignored) {
        }
      }
    }
    return m;
  }

  static void writeJson(OutputStream out, String body) throws IOException {
    byte[] b = body.getBytes("UTF-8");
    String hdr =
        "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: "
            + b.length
            + "\r\nConnection: close\r\n\r\n";
    out.write(hdr.getBytes("UTF-8"));
    out.write(b);
    out.flush();
  }

  static void writeError(OutputStream out, int code, String msg) throws IOException {
    byte[] b = (msg == null ? "error" : msg).getBytes("UTF-8");
    String hdr =
        "HTTP/1.1 "
            + code
            + " Error\r\nContent-Type: text/plain\r\nContent-Length: "
            + b.length
            + "\r\nConnection: close\r\n\r\n";
    out.write(hdr.getBytes("UTF-8"));
    out.write(b);
    out.flush();
  }

  static class DocInfo {
    String name, docId;
    boolean dir;
    long size, modified;
  }

  DocInfo statUri(Uri uri) {
    ContentResolver cr = ctx.getContentResolver();
    Uri queryUri = uri;
    if (DocumentsContract.isTreeUri(uri) && !DocumentsContract.isDocumentUri(ctx, uri)) {
      String treeId = DocumentsContract.getTreeDocumentId(uri);
      queryUri = DocumentsContract.buildDocumentUriUsingTree(uri, treeId);
    }
    try (Cursor c =
        cr.query(
            queryUri,
            new String[] {
              DocumentsContract.Document.COLUMN_DOCUMENT_ID,
              DocumentsContract.Document.COLUMN_DISPLAY_NAME,
              DocumentsContract.Document.COLUMN_MIME_TYPE,
              DocumentsContract.Document.COLUMN_SIZE,
              DocumentsContract.Document.COLUMN_LAST_MODIFIED
            },
            null,
            null,
            null)) {
      if (c != null && c.moveToFirst()) {
        DocInfo d = new DocInfo();
        d.docId = c.getString(0);
        d.name = c.getString(1);
        String mime = c.getString(2);
        d.dir = DocumentsContract.Document.MIME_TYPE_DIR.equals(mime);
        d.size = c.isNull(3) ? 0 : c.getLong(3);
        d.modified = c.isNull(4) ? 0 : c.getLong(4);
        return d;
      }
    } catch (Exception ignored) {
    }
    return null;
  }

  Uri resolveUri(Uri base, String rel) {
    if (rel == null || rel.isEmpty() || ".".equals(rel)) {
      if (DocumentsContract.isTreeUri(base) && !DocumentsContract.isDocumentUri(ctx, base)) {
        return DocumentsContract.buildDocumentUriUsingTree(
            base, DocumentsContract.getTreeDocumentId(base));
      }
      return base;
    }
    if (!DocumentsContract.isTreeUri(base)) return null;
    String curId = DocumentsContract.getTreeDocumentId(base);
    for (String seg : rel.split("/")) {
      if (seg.isEmpty() || ".".equals(seg)) continue;
      if ("..".equals(seg)) return null;
      Uri children = DocumentsContract.buildChildDocumentsUriUsingTree(base, curId);
      String nextId = null;
      try (Cursor c =
          ctx.getContentResolver()
              .query(
                  children,
                  new String[] {
                    DocumentsContract.Document.COLUMN_DOCUMENT_ID,
                    DocumentsContract.Document.COLUMN_DISPLAY_NAME
                  },
                  null,
                  null,
                  null)) {
        if (c != null) {
          while (c.moveToNext()) {
            if (seg.equals(c.getString(1))) {
              nextId = c.getString(0);
              break;
            }
          }
        }
      }
      if (nextId == null) return null;
      curId = nextId;
    }
    return DocumentsContract.buildDocumentUriUsingTree(base, curId);
  }

  JSONArray listUriChildren(Uri dirUri) throws JSONException {
    JSONArray arr = new JSONArray();
    String docId = DocumentsContract.getDocumentId(dirUri);
    Uri children = DocumentsContract.buildChildDocumentsUriUsingTree(dirUri, docId);
    try (Cursor c =
        ctx.getContentResolver()
            .query(
                children,
                new String[] {
                  DocumentsContract.Document.COLUMN_DISPLAY_NAME,
                  DocumentsContract.Document.COLUMN_MIME_TYPE,
                  DocumentsContract.Document.COLUMN_SIZE
                },
                null,
                null,
                null)) {
      if (c != null) {
        while (c.moveToNext()) {
          String name = c.getString(0);
          String mime = c.getString(1);
          long size = c.isNull(2) ? 0 : c.getLong(2);
          boolean isDir = DocumentsContract.Document.MIME_TYPE_DIR.equals(mime);
          arr.put(new JSONObject().put("Name", name).put("Dir", isDir).put("Size", size));
        }
      }
    }
    return arr;
  }

  String hashUri(Uri uri) throws Exception {
    MessageDigest md = MessageDigest.getInstance("SHA-256");
    try (InputStream in = ctx.getContentResolver().openInputStream(uri)) {
      if (in == null) throw new IOException("Cannot open URI");
      byte[] buf = new byte[262144];
      int n;
      while ((n = in.read(buf)) != -1) {
        md.update(buf, 0, n);
      }
    }
    byte[] dig = md.digest();
    StringBuilder sb = new StringBuilder(dig.length * 2);
    for (byte b : dig) sb.append(String.format("%02x", b & 0xff));
    return sb.toString();
  }

  void streamUri(Uri uri, long offset, long n, OutputStream out) throws IOException {
    try (ParcelFileDescriptor pfd = ctx.getContentResolver().openFileDescriptor(uri, "r")) {
      if (pfd == null) {
        writeError(out, 404, "cannot open file");
        return;
      }
      long totalSize = pfd.getStatSize();
      long count = n;
      if (totalSize >= 0 && offset + count > totalSize) {
        count = Math.max(0, totalSize - offset);
      }
      String hdr =
          "HTTP/1.1 200 OK\r\nContent-Length: " + count + "\r\nConnection: close\r\n\r\n";
      out.write(hdr.getBytes("UTF-8"));
      try (FileInputStream fis = new FileInputStream(pfd.getFileDescriptor())) {
        FileChannel ch = fis.getChannel();
        ch.position(offset);
        ByteBuffer bb = ByteBuffer.allocate(262144);
        long rem = count;
        while (rem > 0) {
          bb.clear();
          if (rem < bb.capacity()) bb.limit((int) rem);
          int read = ch.read(bb);
          if (read <= 0) break;
          out.write(bb.array(), 0, read);
          rem -= read;
        }
      }
      out.flush();
    }
  }

  JSONObject getStorageStatus() throws JSONException {
    JSONObject res = new JSONObject();
    boolean allFiles = Environment.isExternalStorageManager();
    res.put("allFiles", allFiles);
    JSONArray roots = new JSONArray();
    StorageManager sm = ctx.getSystemService(StorageManager.class);
    if (sm != null) {
      for (StorageVolume vol : sm.getStorageVolumes()) {
        File dir = vol.getDirectory();
        if (dir != null && dir.exists()) {
          long free = 0, total = 0;
          try {
            StatFs sf = new StatFs(dir.getAbsolutePath());
            free = sf.getAvailableBytes();
            total = sf.getTotalBytes();
          } catch (Exception ignored) {
          }
          String desc = vol.getDescription(ctx);
          String type = vol.isPrimary() ? "internal" : (vol.isRemovable() ? "removable" : "storage");
          roots.put(
              new JSONObject()
                  .put("name", desc != null && !desc.isEmpty() ? desc : dir.getName())
                  .put("path", dir.getAbsolutePath())
                  .put("type", type)
                  .put("freeBytes", free)
                  .put("totalBytes", total));
        }
      }
    }
    for (UriPermission perm : ctx.getContentResolver().getPersistedUriPermissions()) {
      if (perm.isReadPermission()) {
        DocInfo info = statUri(perm.getUri());
        roots.put(
            new JSONObject()
                .put("name", info != null && info.name != null ? "SAF: " + info.name : "SAF Folder")
                .put("path", perm.getUri().toString())
                .put("type", "saf")
                .put("freeBytes", 0)
                .put("totalBytes", 0));
      }
    }
    res.put("roots", roots);
    return res;
  }

  static String categoryOf(String name, boolean dir) {
    if (dir) return "folder";
    int dot = name.lastIndexOf('.');
    String ext = dot >= 0 ? name.substring(dot).toLowerCase(Locale.US) : "";
    if (Arrays.asList(".jpg", ".jpeg", ".png", ".gif", ".webp", ".heic", ".bmp", ".dng").contains(ext))
      return "photos";
    if (Arrays.asList(".mp4", ".mkv", ".mov", ".avi", ".webm", ".m4v", ".3gp").contains(ext))
      return "videos";
    if (Arrays.asList(".mp3", ".aac", ".flac", ".wav", ".ogg", ".m4a", ".opus").contains(ext))
      return "music";
    if (Arrays.asList(".apk", ".apks", ".xapk").contains(ext)) return "apps";
    if (Arrays.asList(".pdf", ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".txt", ".zip", ".rar", ".7z")
        .contains(ext)) return "documents";
    return "other";
  }

  JSONObject browse(String pathOrUri, String category, String query, String sort)
      throws JSONException {
    JSONObject out = new JSONObject();
    JSONObject status = getStorageStatus();
    out.put("roots", status.getJSONArray("roots"));
    out.put("allFiles", status.getBoolean("allFiles"));

    String qLower = query == null ? "" : query.trim().toLowerCase(Locale.US);
    String cat = category == null ? "all" : category.trim().toLowerCase(Locale.US);
    List<JSONObject> items = new ArrayList<>();

    if (!"all".equals(cat) && !"folder".equals(cat) && (pathOrUri == null || pathOrUri.isEmpty())) {
      queryMediaCategory(cat, qLower, items);
      sortItems(items, sort);
      out.put("path", "Category: " + cat);
      out.put("items", new JSONArray(items));
      return out;
    }

    if (pathOrUri == null || pathOrUri.isEmpty()) {
      pathOrUri = Environment.getExternalStorageDirectory().getAbsolutePath();
    }
    out.put("path", pathOrUri);

    if (pathOrUri.startsWith("content://")) {
      Uri u = Uri.parse(pathOrUri);
      Uri docUri =
          DocumentsContract.isTreeUri(u) && !DocumentsContract.isDocumentUri(ctx, u)
              ? DocumentsContract.buildDocumentUriUsingTree(u, DocumentsContract.getTreeDocumentId(u))
              : u;
      String docId = DocumentsContract.getDocumentId(docUri);
      Uri children = DocumentsContract.buildChildDocumentsUriUsingTree(u, docId);
      try (Cursor c =
          ctx.getContentResolver()
              .query(
                  children,
                  new String[] {
                    DocumentsContract.Document.COLUMN_DOCUMENT_ID,
                    DocumentsContract.Document.COLUMN_DISPLAY_NAME,
                    DocumentsContract.Document.COLUMN_MIME_TYPE,
                    DocumentsContract.Document.COLUMN_SIZE,
                    DocumentsContract.Document.COLUMN_LAST_MODIFIED
                  },
                  null,
                  null,
                  null)) {
        if (c != null) {
          while (c.moveToNext()) {
            String cid = c.getString(0);
            String name = c.getString(1);
            String mime = c.getString(2);
            long size = c.isNull(3) ? 0 : c.getLong(3);
            long mod = c.isNull(4) ? 0 : c.getLong(4);
            boolean isDir = DocumentsContract.Document.MIME_TYPE_DIR.equals(mime);
            String itemCat = categoryOf(name, isDir);
            if (!"all".equals(cat) && !isDir && !cat.equals(itemCat)) continue;
            if (!qLower.isEmpty() && !name.toLowerCase(Locale.US).contains(qLower)) continue;
            Uri itemUri = DocumentsContract.buildDocumentUriUsingTree(u, cid);
            items.add(
                new JSONObject()
                    .put("name", name)
                    .put("path", itemUri.toString())
                    .put("dir", isDir)
                    .put("size", size)
                    .put("modified", mod)
                    .put("category", itemCat));
          }
        }
      } catch (Exception e) {
        out.put("error", "Unable to read SAF folder: " + e.getMessage());
      }
      sortItems(items, sort);
      out.put("items", new JSONArray(items));
      return out;
    }

    String normalized = pathOrUri.replace('\\', '/');
    if (normalized.contains("/Android/data") || normalized.contains("/Android/obb")) {
      out.put(
          "error",
          "Protected by Android. Android/data and Android/obb are restricted on this OS version.");
      out.put("items", new JSONArray());
      return out;
    }

    File dir = new File(pathOrUri);
    if (!dir.exists() || !dir.isDirectory()) {
      out.put("error", "Location is unavailable or inaccessible.");
      out.put("items", new JSONArray());
      return out;
    }
    File[] ls = dir.listFiles();
    if (ls == null) {
      out.put(
          "error",
          Environment.isExternalStorageManager()
              ? "Permission denied by system for this folder."
              : "Storage permission required. Allow full storage access or pick a folder with SAF.");
      out.put("items", new JSONArray());
      return out;
    }
    for (File f : ls) {
      String name = f.getName();
      if (name.startsWith(".")) continue;
      boolean isDir = f.isDirectory();
      String itemCat = categoryOf(name, isDir);
      if (!"all".equals(cat) && !isDir && !cat.equals(itemCat)) continue;
      if (!qLower.isEmpty() && !name.toLowerCase(Locale.US).contains(qLower)) continue;
      items.add(
          new JSONObject()
              .put("name", name)
              .put("path", f.getAbsolutePath())
              .put("dir", isDir)
              .put("size", isDir ? 0 : f.length())
              .put("modified", f.lastModified())
              .put("category", itemCat));
    }
    sortItems(items, sort);
    out.put("items", new JSONArray(items));
    return out;
  }

  void queryMediaCategory(String cat, String qLower, List<JSONObject> items) {
    Uri table = MediaStore.Files.getContentUri("external");
    String sel = null;
    String[] args = null;
    if ("photos".equals(cat)) table = MediaStore.Images.Media.EXTERNAL_CONTENT_URI;
    else if ("videos".equals(cat)) table = MediaStore.Video.Media.EXTERNAL_CONTENT_URI;
    else if ("music".equals(cat)) table = MediaStore.Audio.Media.EXTERNAL_CONTENT_URI;
    else if ("apps".equals(cat)) {
      sel = MediaStore.Files.FileColumns.DISPLAY_NAME + " LIKE ?";
      args = new String[] {"%.apk"};
    } else if ("documents".equals(cat)) {
      sel =
          MediaStore.Files.FileColumns.MEDIA_TYPE
              + "="
              + MediaStore.Files.FileColumns.MEDIA_TYPE_DOCUMENT;
    }
    String[] proj = {
      MediaStore.MediaColumns._ID,
      MediaStore.MediaColumns.DISPLAY_NAME,
      MediaStore.MediaColumns.SIZE,
      MediaStore.MediaColumns.DATE_MODIFIED,
      MediaStore.MediaColumns.DATA
    };
    try (Cursor c =
        ctx.getContentResolver()
            .query(table, proj, sel, args, MediaStore.MediaColumns.DATE_MODIFIED + " DESC")) {
      if (c != null) {
        int count = 0;
        while (c.moveToNext() && count < 400) {
          long id = c.getLong(0);
          String name = c.getString(1);
          if (name == null) continue;
          if (!qLower.isEmpty() && !name.toLowerCase(Locale.US).contains(qLower)) continue;
          long size = c.getLong(2);
          long mod = c.getLong(3) * 1000L;
          String data = c.getString(4);
          String path =
              (data != null && new File(data).canRead())
                  ? data
                  : ContentUris.withAppendedId(table, id).toString();
          items.add(
              new JSONObject()
                  .put("name", name)
                  .put("path", path)
                  .put("dir", false)
                  .put("size", size)
                  .put("modified", mod)
                  .put("category", cat));
          count++;
        }
      }
    } catch (Exception ignored) {
    }
  }

  static void sortItems(List<JSONObject> items, String sort) {
    final String mode = sort == null ? "name" : sort.toLowerCase(Locale.US);
    Collections.sort(
        items,
        (a, b) -> {
          boolean da = a.optBoolean("dir");
          boolean db = b.optBoolean("dir");
          if (da != db) return da ? -1 : 1;
          if ("size".equals(mode)) return Long.compare(b.optLong("size"), a.optLong("size"));
          if ("date".equals(mode)) return Long.compare(b.optLong("modified"), a.optLong("modified"));
          if ("type".equals(mode)) {
            int c = a.optString("category").compareToIgnoreCase(b.optString("category"));
            if (c != 0) return c;
          }
          return a.optString("name").compareToIgnoreCase(b.optString("name"));
        });
  }
}
