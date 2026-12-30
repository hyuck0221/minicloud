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

  private CancellationSignal cancellation;

  void cancel() {
    if (cancellation != null) cancellation.cancel();
  }

  void sign(
      JSONObject request,
      String action,
      Consumer<JSONObject> reply,
      Consumer<String> error) {
    try {
      String id = request.getString("ID");
      String code = request.getString("Code");
      String challenge = request.getString("Challenge");
      if (!code.matches("[0-9]{6}")
          || !id.matches("[A-Z2-7]{26}")
          || !challenge.matches("minicloud/qr/v1\n" + id + "\n[0-9a-f]{64}\n[0-9]+")
          || !(action.equals("approve") || action.equals("deny"))) {
        error.accept("승인 요청을 확인할 수 없습니다.");
        return;
      }
      cancel();
      cancellation = new CancellationSignal();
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
          cancellation,
          activity.getMainExecutor(),
          new BiometricPrompt.AuthenticationCallback() {
            @Override
            public void onAuthenticationSucceeded(BiometricPrompt.AuthenticationResult result) {
              try {
                Signature signer = result.getCryptoObject().getSignature();
                signer.update((challenge + "\n" + action).getBytes(StandardCharsets.UTF_8));
                reply.accept(
                    new JSONObject()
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
