package org.minicloud.android;

import android.app.*;
import android.content.*;
import android.graphics.*;
import android.graphics.drawable.GradientDrawable;
import android.net.Uri;
import android.os.Bundle;
import android.text.InputType;
import android.view.*;
import android.webkit.*;
import android.widget.*;
import com.google.zxing.client.android.Intents;
import com.journeyapps.barcodescanner.CaptureActivity;
import java.net.URI;
import java.util.*;
import org.json.JSONObject;

public final class MainActivity extends Activity {
  private static final int PICK = 10, SCAN = 11, BLUE = 0xff225bea, INK = 0xff16233b;
  private LinearLayout root;
  private WebView web;
  private WebMessagePort channel;
  private ValueCallback<Uri[]> selection;
  private Button scan;
  private Approval approval;
  private Download download;
  private String origin, scanned;
  private SharedPreferences prefs;
  private boolean ready;

  @Override
  protected void onCreate(Bundle state) {
    super.onCreate(state);
    prefs = getSharedPreferences("host", MODE_PRIVATE);
    root = new LinearLayout(this);
    root.setOrientation(LinearLayout.VERTICAL);
    setContentView(root);
    getWindow().setDecorFitsSystemWindows(false);
    root.setOnApplyWindowInsetsListener(
        (v, i) -> {
          Insets edges =
              i.getInsets(
                  WindowInsets.Type.systemBars()
                      | WindowInsets.Type.displayCutout()
                      | WindowInsets.Type.ime());
          v.setPadding(edges.left, edges.top, edges.right, edges.bottom);
          return WindowInsets.CONSUMED;
        });
    registerBackHandler();
    String saved = prefs.getString("origin", "");
    if (saved.isEmpty()) setup("");
    else connect(saved);
  }

  private void registerBackHandler() {
    if (android.os.Build.VERSION.SDK_INT >= 33)
      getOnBackInvokedDispatcher().registerOnBackInvokedCallback(0, this::back);
  }

  @Override
  @android.annotation.SuppressLint(
      "GestureBackNavigation") // Only API 30–32. API 33+ registers OnBackInvokedCallback.
  public void onBackPressed() {
    back();
  }

  private void back() {
    if (web == null) {
      finish();
      return;
    }
    web.evaluateJavascript(
        "typeof androidBack==='function' && androidBack()",
        value -> {
          if (!"true".equals(value)) moveTaskToBack(true);
        });
  }

  private int dp(int x) {
    return Math.round(x * getResources().getDisplayMetrics().density);
  }

  private GradientDrawable box(int color, int radius) {
    GradientDrawable bg = new GradientDrawable();
    bg.setColor(color);
    bg.setCornerRadius(dp(radius));
    return bg;
  }

  private TextView label(String text, int size, int color) {
    TextView view = new TextView(this);
    view.setText(text);
    view.setTextColor(color);
    view.setTextSize(size);
    view.setLineSpacing(dp(3), 1);
    return view;
  }

  private Button button(String text, boolean primary) {
    Button b = new Button(this);
    b.setText(text);
    b.setAllCaps(false);
    b.setTextSize(15);
    b.setTextColor(primary ? Color.WHITE : BLUE);
    b.setBackground(
        new android.graphics.drawable.RippleDrawable(
            android.content.res.ColorStateList.valueOf(0x30225bea),
            box(primary ? BLUE : 0xffedf3ff, 14),
            null));
    b.setElevation(0);
    b.setStateListAnimator(null);
    return b;
  }

  private void setup(String message) {
    closePage();
    root.removeAllViews();
    root.setBackgroundColor(0xfff5f8fe);
    ScrollView scroll = new ScrollView(this);
    scroll.setFillViewport(true);
    root.addView(scroll, -1, -1);
    FrameLayout frame = new FrameLayout(this);
    scroll.addView(frame);
    LinearLayout form = new LinearLayout(this);
    form.setOrientation(LinearLayout.VERTICAL);
    form.setPadding(dp(26), dp(32), dp(26), dp(32));
    frame.addView(form, new FrameLayout.LayoutParams(-1, -2, Gravity.CENTER));
    frame.addOnLayoutChangeListener(
        (v, l, t, r, b, ol, ot, or, ob) -> {
          int width = Math.min(r - l, dp(490));
          if (form.getLayoutParams().width != width) {
            form.getLayoutParams().width = width;
            form.requestLayout();
          }
        });
    TextView brand = label("minicloud", 21, BLUE);
    brand.setTypeface(Typeface.DEFAULT_BOLD);
    brand.setCompoundDrawablesRelativeWithIntrinsicBounds(R.drawable.cloud, 0, 0, 0);
    brand.setCompoundDrawablePadding(dp(12));
    brand.setGravity(Gravity.CENTER_VERTICAL);
    form.addView(brand);
    TextView title = label("내 Mac에 연결", 30, INK);
    title.setTypeface(Typeface.DEFAULT_BOLD);
    title.setPadding(0, dp(40), 0, dp(8));
    form.addView(title);
    TextView info =
        label("Mac의 minicloud에 표시된 HTTPS 주소를 입력하세요. 처음 연결할 때 두 화면의 번호를 확인합니다.", 16, 0xff54647d);
    info.setPadding(0, 0, 0, dp(22));
    form.addView(info);
    EditText input = new EditText(this);
    input.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_URI);
    input.setSingleLine();
    input.setHint("https://my-mac.example.com");
    input.setText(origin == null ? "" : origin);
    input.setTextSize(16);
    input.setTextColor(INK);
    GradientDrawable border = box(Color.WHITE, 14);
    border.setStroke(dp(1), 0xffc7d5eb);
    input.setBackground(border);
    input.setPadding(dp(16), 0, dp(16), 0);
    form.addView(input, -1, dp(58));
    TextView error = label(message, 14, 0xffb53131);
    error.setPadding(0, dp(6), 0, dp(6));
    form.addView(error);
    Button go = button("연결하기", true);
    form.addView(go, -1, dp(54));
    go.setOnClickListener(
        v -> {
          try {
            String raw = input.getText().toString().trim();
            URI uri = new URI(raw.contains("://") ? raw : "https://" + raw);
            if (!"https".equalsIgnoreCase(uri.getScheme())
                || uri.getHost() == null
                || uri.getUserInfo() != null
                || !uri.getPath().matches("/?")
                || uri.getRawQuery() != null
                || uri.getRawFragment() != null
                || uri.getPort() == 0
                || uri.getPort() > 65535) throw new IllegalArgumentException();
            connect(
                "https://"
                    + uri.getHost().toLowerCase(Locale.ROOT)
                    + (uri.getPort() < 0 || uri.getPort() == 443 ? "" : ":" + uri.getPort()));
          } catch (Exception e) {
            error.setText("경로 없이 HTTPS 주소와 포트만 입력하세요.");
          }
        });
    input.setOnEditorActionListener((v, i, e) -> go.performClick());
    TextView hint =
        label("QR 로그인 승인에는 화면 잠금이 필요합니다.\n자체 인증서는 Mac에서 발급한 CA를 먼저 설치하세요.", 13, 0xff586982);
    hint.setPadding(0, dp(20), 0, 0);
    form.addView(hint);
  }

  private void connect(String address) {
    origin = address;
    root.removeAllViews();
    root.setBackgroundColor(Color.WHITE);
    LinearLayout bar = new LinearLayout(this);
    bar.setGravity(Gravity.CENTER_VERTICAL);
    bar.setPadding(dp(12), dp(5), dp(12), dp(5));
    root.addView(bar, -1, dp(58));
    Button host = button(Uri.parse(address).getAuthority(), false);
    host.setSingleLine();
    host.setEllipsize(android.text.TextUtils.TruncateAt.END);
    host.setOnClickListener(
        v ->
            new AlertDialog.Builder(this)
                .setTitle(origin)
                .setMessage("다시 연결하거나 주소를 변경하면 진행 중인 전송과 저장하지 않은 수정이 중단됩니다.")
                .setNegativeButton("취소", null)
                .setNeutralButton("주소 변경", (d, b) -> setup(""))
                .setPositiveButton("다시 연결", (d, b) -> web.reload())
                .show());
    bar.addView(host, new LinearLayout.LayoutParams(0, -1, 1));
    scan = button("QR 승인", true);
    scan.setOnClickListener(
        v ->
            startActivityForResult(
                new Intent(this, CaptureActivity.class)
                    .setAction(Intents.Scan.ACTION)
                    .putExtra(Intents.Scan.FORMATS, "QR_CODE")
                    .putExtra(Intents.Scan.ORIENTATION_LOCKED, false)
                    .putExtra(Intents.Scan.BEEP_ENABLED, false)
                    .putExtra(Intents.Scan.PROMPT_MESSAGE, "직접 연 브라우저의 QR 코드를 비춰 주세요"),
                SCAN));
    scan.setVisibility(View.GONE);
    LinearLayout.LayoutParams params = new LinearLayout.LayoutParams(dp(102), -1);
    params.leftMargin = dp(8);
    bar.addView(scan, params);
    web = new WebView(this);
    root.addView(web, new LinearLayout.LayoutParams(-1, 0, 1));
    WebSettings settings = web.getSettings();
    settings.setAllowFileAccess(false);
    settings.setAllowContentAccess(true);
    settings.setJavaScriptEnabled(true);
    settings.setDomStorageEnabled(true);
    settings.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
    settings.setUserAgentString(settings.getUserAgentString() + " MinicloudAndroid/1");
    web.setWebChromeClient(
        new WebChromeClient() {
          @Override
          public boolean onShowFileChooser(
              WebView view, ValueCallback<Uri[]> callback, FileChooserParams params) {
            if (!ready || selection != null) return false;
            selection = callback;
            startActivityForResult(
                new Intent(Intent.ACTION_OPEN_DOCUMENT)
                    .addCategory(Intent.CATEGORY_OPENABLE)
                    .setType("*/*")
                    .putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true),
                PICK);
            return true;
          }
        });
    web.setWebViewClient(
        new WebViewClient() {
          @Override
          public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest r) {
            return !r.getUrl().toString().equals(address + "/");
          }

          @Override
          public void onPageStarted(WebView v, String url, Bitmap icon) {
            if (v == web) disconnect();
          }

          @Override
          public void onReceivedSslError(
              WebView v, SslErrorHandler handler, android.net.http.SslError error) {
            handler.cancel();
            v.post(
                () -> {
                  if (v == web) setup("인증서를 확인할 수 없습니다. Mac의 접속 주소와 CA 설치, 기기 시간을 확인하세요.");
                });
          }

          @Override
          public void onReceivedError(WebView v, WebResourceRequest r, WebResourceError e) {
            if (v == web && r.isForMainFrame())
              v.post(
                  () -> {
                    if (v == web) setup("Mac의 실행 상태와 네트워크, 인증서를 확인하세요.");
                  });
          }

          @Override
          public void onPageFinished(WebView v, String url) {
            if (v != web || !url.equals(address + "/") || channel != null) return;
            WebMessagePort[] ports = v.createWebMessageChannel();
            channel = ports[0];
            channel.setWebMessageCallback(
                new WebMessagePort.WebMessageCallback() {
                  @Override
                  public void onMessage(WebMessagePort port, WebMessage message) {
                    if (port != channel) return;
                    try {
                      receive(new JSONObject(message.getData()));
                    } catch (Exception e) {
                      notice("요청을 처리할 수 없습니다.");
                    }
                  }
                });
            v.postWebMessage(
                new WebMessage("minicloud", new WebMessagePort[] {ports[1]}), Uri.parse(address));
            String key = "";
            try {
              approval = new Approval(MainActivity.this, address);
              key = approval.publicKey();
            } catch (Exception e) {
              notice("기기 잠금과 승인 키를 확인하세요.");
            }
            send(Map.of("type", "init", "key", key));
          }
        });
    web.loadUrl(address + "/");
  }

  private void receive(JSONObject m) throws Exception {
    String type = m.getString("type");
    if (type.equals("ready")) {
      ready = true;
      prefs.edit().putString("origin", origin).apply();
      if (m.getBoolean("approval")) scan.setVisibility(View.VISIBLE);
      return;
    }
    if (!ready) return;
    switch (type) {
      case "confirm":
        if (!m.getString("ID").equals(scanned)) return;
        scanned = null;
        WebMessagePort target = channel;
        approval.confirm(
            m,
            response -> {
              if (channel == target) channel.postMessage(new WebMessage(response.toString()));
            },
            this::notice);
        break;
      case "notice":
        notice(m.getString("text"));
        break;
      case "download":
        if (download != null) {
          notice("현재 다운로드가 끝나면 다시 시도하세요.");
          return;
        }
        String path = m.getString("path"), name = m.getString("name");
        if (!path.matches("/api/(download|archive)\\?.+")) return;
        WebMessagePort current = channel;
        download =
            new Download(
                getContentResolver(),
                status ->
                    runOnUiThread(
                        () -> {
                          if (channel != current) return;
                          if (status.equals("cancel") || status.equals("done")) {
                            download = null;
                            notice(status.equals("done") ? "다운로드 폴더에 저장했습니다." : "다운로드가 중단되었습니다.");
                          }
                          if (!status.equals("done")) send(Map.of("type", status, "path", path));
                        }));
        download.start(name);
        notice("다운로드 중 · " + name);
        break;
      case "chunk":
        if (download != null) download.write(m.getString("data"));
        break;
      case "end":
        if (download != null) download.finish();
        break;
      case "failed":
        if (download != null) download.cancel();
        break;
    }
  }

  private void send(Map<String, String> data) {
    if (channel != null) channel.postMessage(new WebMessage(new JSONObject(data).toString()));
  }

  private void notice(String message) {
    Toast.makeText(this, message, Toast.LENGTH_LONG).show();
  }

  @Override
  protected void onActivityResult(int request, int result, Intent data) {
    super.onActivityResult(request, result, data);
    if (request == PICK && selection != null) {
      ArrayList<Uri> files = new ArrayList<>();
      if (result == RESULT_OK && data != null) {
        ClipData clip = data.getClipData();
        if (clip != null)
          for (int i = 0; i < clip.getItemCount(); i++) files.add(clip.getItemAt(i).getUri());
        else files.add(data.getData());
      }
      files.removeIf(uri -> uri == null || !"content".equals(uri.getScheme()));
      selection.onReceiveValue(files.isEmpty() ? null : files.toArray(new Uri[0]));
      selection = null;
    }
    if (request == SCAN && result == RESULT_OK && data != null && ready) {
      String text = data.getStringExtra(Intents.Scan.RESULT);
      if (text == null || !text.matches("minicloud:v1:[A-Z2-7]{26}")) {
        notice("minicloud 로그인 QR을 확인하세요.");
        return;
      }
      scanned = text.substring(text.lastIndexOf(':') + 1);
      send(Map.of("type", "qr", "Action", "inspect", "ID", scanned));
    }
  }

  private void disconnect() {
    ready = false;
    scanned = null;
    if (scan != null) scan.setVisibility(View.GONE);
    if (selection != null) {
      selection.onReceiveValue(null);
      selection = null;
    }
    if (channel != null) {
      channel.close();
      channel = null;
    }
    if (download != null) {
      download.cancel();
      download = null;
    }
  }

  private void closePage() {
    disconnect();
    if (web != null) {
      root.removeView(web);
      web.destroy();
      web = null;
    }
  }

  @Override
  protected void onDestroy() {
    closePage();
    super.onDestroy();
  }
}
