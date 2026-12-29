package org.minicloud.android;

import android.content.*;
import android.net.Uri;
import android.provider.MediaStore;
import android.util.Base64;
import java.io.*;
import java.util.concurrent.*;
import java.util.function.Consumer;

// Serialize writes and acknowledge each chunk before the page reads another.
final class Download {
  private final ContentResolver resolver;
  private final ExecutorService queue = Executors.newSingleThreadExecutor();
  private final Consumer<String> result;
  private Uri file;
  private OutputStream stream;
  private boolean finished;

  Download(ContentResolver resolver, Consumer<String> result) {
    this.resolver = resolver;
    this.result = result;
  }

  void start(String name) {
    submit(
        () -> {
          ContentValues meta = new ContentValues();
          meta.put(MediaStore.Downloads.DISPLAY_NAME, name);
          meta.put(MediaStore.Downloads.IS_PENDING, 1);
          file = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, meta);
          stream = resolver.openOutputStream(file);
          if (stream == null) throw new IOException();
          result.accept("save");
        });
  }

  void write(String data) {
    submit(
        () -> {
          stream.write(Base64.decode(data, Base64.NO_WRAP));
          result.accept("next");
        });
  }

  void finish() {
    submit(
        () -> {
          stream.close();
          ContentValues meta = new ContentValues();
          meta.put(MediaStore.Downloads.IS_PENDING, 0);
          if (resolver.update(file, meta, null, null) != 1) throw new IOException();
          finished = true;
          result.accept("done");
          queue.shutdown();
        });
  }

  void cancel() {
    submit(
        () -> {
          throw new IOException();
        });
  }

  private interface Operation {
    void run() throws IOException;
  }

  private void submit(Operation operation) {
    if (queue.isShutdown()) return;
    try {
      queue.execute(
          () -> {
            if (finished) return;
            try {
              operation.run();
            } catch (Exception e) {
              finished = true;
              try {
                if (stream != null) stream.close();
              } catch (Exception ignored) {
              }
              try {
                if (file != null) resolver.delete(file, null, null);
              } catch (Exception ignored) {
              }
              result.accept("cancel");
              queue.shutdown();
            }
          });
    } catch (RejectedExecutionException ignored) {
      /* Finished while closing the page. */
    }
  }
}
