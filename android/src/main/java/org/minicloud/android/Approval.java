package org.minicloud.android;

import android.app.*;
import android.hardware.biometrics.*;
import android.os.CancellationSignal;
import android.security.keystore.*;
import android.util.Base64;
import java.nio.charset.StandardCharsets;
import java.security.*;
import java.security.spec.ECGenParameterSpec;
import java.util.function.Consumer;
import org.json.JSONObject;

final class Approval {
  private final Activity activity;
  private final String alias;
  private final KeyStore store;
  private static final int AUTH =
      BiometricManager.Authenticators.BIOMETRIC_STRONG
          | BiometricManager.Authenticators.DEVICE_CREDENTIAL;

  Approval(Activity activity, String origin) throws Exception {
    this.activity = activity;
    alias = "minicloud.approval." + origin;
    store = KeyStore.getInstance("AndroidKeyStore");
    store.load(null);
  }

  String publicKey() throws Exception {
    if (!activity.getSystemService(KeyguardManager.class).isDeviceSecure()) return "";
    if (!store.containsAlias(alias)) {
      KeyPairGenerator generator = KeyPairGenerator.getInstance("EC", "AndroidKeyStore");
      generator.initialize(
          new KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_SIGN)
              .setAlgorithmParameterSpec(new ECGenParameterSpec("secp256r1"))
              .setDigests(KeyProperties.DIGEST_SHA256)
              .setUserAuthenticationRequired(true)
              .setUserAuthenticationParameters(
                  0, KeyProperties.AUTH_BIOMETRIC_STRONG | KeyProperties.AUTH_DEVICE_CREDENTIAL)
              .build());
      generator.generateKeyPair();
    }
    return Base64.encodeToString(
        store.getCertificate(alias).getPublicKey().getEncoded(), Base64.NO_WRAP);
  }

  void confirm(JSONObject request, Consumer<JSONObject> reply, Consumer<String> error)
      throws Exception {
    String code = request.getString("Code");
    String id = request.getString("ID");
    String challenge = request.getString("Challenge");
    if (!code.matches("[0-9]{6}")
        || !id.matches("[A-Z2-7]{26}")
        || !challenge.matches("minicloud/qr/v1\n" + id + "\n[0-9a-f]{64}\n[0-9]+"))
      throw new SecurityException();
    String scope = request.getBoolean("Remember") ? "이 브라우저를 계속 허용" : "이번 세션만 허용";
    new AlertDialog.Builder(activity)
        .setTitle("확인 번호   " + code)
        .setMessage(
            request.getString("Name")
                + "   ·   "
                + request.getInt("Seconds")
                + "초 남음\n"
                + scope
                + "\n\n모든 파일을 보고 변경할 수 있습니다. 직접 연 브라우저와 번호가 일치할 때만 승인하세요.")
        .setNeutralButton("취소", null)
        .setNegativeButton("거절", (d, b) -> sign(id, challenge, "deny", code, reply, error))
        .setPositiveButton("승인", (d, b) -> sign(id, challenge, "approve", code, reply, error))
        .show();
  }

  private void sign(
      String id,
      String challenge,
      String action,
      String code,
      Consumer<JSONObject> reply,
      Consumer<String> error) {
    try {
      Signature signature = Signature.getInstance("SHA256withECDSA");
      signature.initSign((PrivateKey) store.getKey(alias, null));
      BiometricPrompt prompt =
          new BiometricPrompt.Builder(activity)
              .setTitle("브라우저 연결 " + (action.equals("approve") ? "승인" : "거절"))
              .setSubtitle("확인 번호 " + code)
              .setAllowedAuthenticators(AUTH)
              .build();
      prompt.authenticate(
          new BiometricPrompt.CryptoObject(signature),
          new CancellationSignal(),
          activity.getMainExecutor(),
          new BiometricPrompt.AuthenticationCallback() {
            @Override
            public void onAuthenticationSucceeded(BiometricPrompt.AuthenticationResult result) {
              try {
                Signature signer = result.getCryptoObject().getSignature();
                signer.update((challenge + "\n" + action).getBytes(StandardCharsets.UTF_8));
                reply.accept(
                    new JSONObject()
                        .put("type", "qr")
                        .put("ID", id)
                        .put("Action", action)
                        .put("Signature", Base64.encodeToString(signer.sign(), Base64.NO_WRAP)));
              } catch (Exception e) {
                error.accept("요청에 서명하지 못했습니다.");
              }
            }

            @Override
            public void onAuthenticationError(int code, CharSequence message) {
              error.accept(message.toString());
            }
          });
    } catch (Exception e) {
      error.accept("승인 키를 사용할 수 없습니다. Mac에서 해제하고 다시 등록하세요.");
    }
  }
}
