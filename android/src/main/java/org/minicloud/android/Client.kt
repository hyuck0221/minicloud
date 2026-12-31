package org.minicloud.android

import android.app.Activity
import android.content.SharedPreferences
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import java.io.*
import java.security.*
import java.security.spec.ECGenParameterSpec
import java.util.UUID
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.*
import kotlinx.coroutines.channels.awaitClose
import kotlinx.coroutines.flow.callbackFlow
import kotlinx.coroutines.flow.conflate
import okhttp3.*
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.*
import protocol.Protocol

fun json(vararg pairs: Pair<String, Any?>) = JSONObject(mapOf(*pairs))

fun JSONArray.objects() = List(length()) { getJSONObject(it) }

fun endpoint(path: String, vararg args: Pair<String, Any>) =
    HttpUrl.Builder()
        .scheme("https")
        .host("localhost")
        .addPathSegments("api/$path")
        .apply { args.forEach { (k, v) -> addQueryParameter(k, v.toString()) } }
        .build()
        .toString()
        .removePrefix("https://localhost/api/")

class Expired : IOException()

class RegistrationDenied : IOException()

data class Reply(val data: ByteArray, val status: Int, val headers: Headers) {
    fun text() = data.toString(Charsets.UTF_8)

    fun obj() = JSONObject(text())

    fun list() = JSONArray(text()).objects()
}

internal val webRTCLink = Regex("""https://minicloud[.]hshim[.]dev/#rtc=[A-Za-z0-9_-]{43}""")

class Client(val origin: String, private val prefs: SharedPreferences) {
    private val base = origin.substringBefore("/#rtc=")
    init {
        require(base != origin && origin.substringAfter("/#rtc=").matches(Regex("[A-Za-z0-9_-]{43}")))
    }

    private val peer = Protocol.newPeer(base, origin.substringAfter("/#rtc="))
    private val http =
        OkHttpClient.Builder()
            .addInterceptor(WebRTC(peer))
            .followRedirects(false)
            .retryOnConnectionFailure(false)
            .readTimeout(45, TimeUnit.SECONDS)
            .writeTimeout(45, TimeUnit.SECONDS)
            .build()
    private lateinit var session: protocol.Session
    internal var approval: Approval? = null
        private set

    private val pin
        get() = prefs.getString("host:$origin", "").orEmpty()

    fun close() {
        approval?.cancel()
        // Peer shutdown may block while transfers are being cancelled.
        http.dispatcher.executorService.execute {
            http.dispatcher.cancelAll()
            peer.close()
            http.connectionPool.evictAll()
        }
    }

    suspend fun connect(
        activity: Activity,
        remember: Boolean,
        allowQR: Boolean,
        requestApproval: Boolean,
        code: (String) -> Unit,
    ) =
        withContext(Dispatchers.IO) {
            val known = pin.isNotEmpty()
            val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
            val alias = "minicloud.identity.$origin"
            if (!store.containsAlias(alias)) {
                check(!known) { "기기 등록 키가 없습니다. 등록을 초기화하세요." }
                KeyPairGenerator.getInstance("EC", "AndroidKeyStore")
                    .apply {
                        initialize(
                            KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_SIGN)
                                .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
                                .setDigests(KeyProperties.DIGEST_SHA256)
                                .build()
                        )
                    }
                    .generateKeyPair()
            }
            val approver =
                if (allowQR)
                    Approval(activity, origin).let {
                        it.publicKey().also { key ->
                            check(key.isNotEmpty()) { "기기 잠금을 설정한 뒤 다시 시도하세요." }
                            approval = it
                        }
                    }
                else ""
            val s =
                Protocol.newSession(
                    store.getCertificate(alias).publicKey.encoded,
                    approver,
                    remember,
                )
            // Only a user-initiated request can pair again. Still verify the pinned Mac key.
            val hello = s.hello(known && !requestApproval)
            val reply = exchange("device/start", hello.toByteArray(), plain = true).text()
            val transcript = s.verify(reply, pin)
            val host = JSONObject(reply)
            val signed =
                Signature.getInstance("SHA256withECDSA").run {
                    initSign(store.getKey(alias, null) as PrivateKey)
                    update(transcript.toByteArray())
                    Protocol.finishSignature(sign())
                }
            val finish =
                json("ID" to host.getString("ID"), "Signature" to signed).toString().toByteArray()
            while (true) {
                ensureActive()
                when (exchange("device/finish", finish, plain = true).status) {
                    204 -> break
                    202 -> {
                        withContext(Dispatchers.Main) { code(Protocol.code(transcript)) }
                        delay(1000)
                    }
                    else -> error("Mac의 응답을 확인하세요.")
                }
            }
            ensureActive()
            session = s
            if (remember)
                prefs
                    .edit()
                    .putString("host:$origin", host.getString("Host"))
                    .putBoolean("qr:$origin", allowQR)
                    .putString("origin", origin)
                    .apply()
        }

    suspend fun call(path: String, body: Any? = null) =
        withContext(Dispatchers.IO) {
            exchange(
                path,
                when (body) {
                    null -> null
                    is ByteArray -> body
                    else -> body.toString().toByteArray()
                },
            )
        }

    private fun prepare(
        path: String,
        method: String,
        plain: Boolean = false,
        range: String = "",
    ): Pair<Request.Builder, protocol.Request?> {
        val builder =
            Request.Builder()
                .url("$base/api/$path")
                .header("X-Minicloud", "1")
                .header("User-Agent", "minicloud Android")
        val url = builder.build().url
        val req =
            if (plain) null
            else
                session.authorize(
                    (System.currentTimeMillis() / 1000).toString(),
                    UUID.randomUUID().toString(),
                    method,
                    url.encodedPath + (url.encodedQuery?.let { "?$it" } ?: ""),
                    range,
                )
        if (req != null) builder.header("Authorization", req.header())
        if (range.isNotEmpty()) builder.header("Range", range)
        return builder to req
    }

    // Server events carry only invalidations. Fetch file data over a fresh sealed request.
    fun changes() =
        callbackFlow {
                val call = http.newCall(prepare("events", "GET").first.build())
                call.enqueue(
                    object : Callback {
                        override fun onFailure(call: Call, e: IOException) {
                            close(e)
                        }

                        override fun onResponse(call: Call, response: Response) {
                            try {
                                response.use {
                                    if (it.code == 401) throw Expired()
                                    if (!it.isSuccessful) throw IOException()
                                    val source = it.body!!.source()
                                    while (!call.isCanceled()) {
                                        val line = source.readUtf8LineStrict(1024)
                                        if (line.startsWith("data:")) trySend(Unit)
                                    }
                                }
                            } catch (e: Exception) {
                                close(e)
                            }
                        }
                    }
                )
                awaitClose { http.dispatcher.executorService.execute { call.cancel() } }
            }
            .conflate()

    // Sign the exact encoded URL sent by OkHttp. Downloads and media never need a plaintext cache.
    fun exchange(
        path: String,
        body: ByteArray? = null,
        plain: Boolean = false,
        range: String = "",
        sink: OutputStream? = null,
        limit: Int = 16 * 1024 * 1024,
    ): Reply {
        val (builder, req) = prepare(path, if (body == null) "GET" else "POST", plain, range)
        if (body != null) builder.post((req?.seal(body) ?: body).toRequestBody())
        http.newCall(builder.build()).execute().use { response ->
            if (response.code == 401 && !plain) throw Expired()
            if (response.code == 403 && path == "device/start" && pin.isNotEmpty())
                throw RegistrationDenied()
            val input = response.body!!.byteStream()
            if (!response.isSuccessful) {
                val message = input.readBounded(1024).toString(Charsets.UTF_8).trim()
                error(
                    message.takeIf { it.isNotEmpty() && !it.contains('<') }
                        ?: "Mac 요청 오류 (${response.code})"
                )
            }
            val buffer = ByteArrayOutputStream()
            if (plain) buffer.write(input.readBounded(32768))
            else if (response.code in listOf(200, 206) && !path.startsWith("turn?")) {
                check(response.header("X-Minicloud-Sealed") == "age") { "응답 암호화를 확인할 수 없습니다." }
                val stream = req!!.open { input.readBounded(65536) }
                while (true) {
                    val chunk = stream.next()
                    if (chunk == null || chunk.isEmpty()) break
                    check(sink != null || buffer.size() + chunk.size <= limit) {
                        "미리보기 크기 제한을 초과했습니다."
                    }
                    (sink ?: buffer).write(chunk)
                }
            }
            return Reply(buffer.toByteArray(), response.code, response.headers)
        }
    }
}

fun InputStream.readBounded(size: Int): ByteArray {
    val data = ByteArray(size)
    var used = 0
    while (used < size) {
        val n = read(data, used, size - used)
        if (n < 0) break
        used += n
    }
    return if (used == size) data else data.copyOf(used)
}
