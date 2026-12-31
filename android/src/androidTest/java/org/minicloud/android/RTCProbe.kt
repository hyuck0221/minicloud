package org.minicloud.android

import android.app.Activity
import android.app.Instrumentation
import android.content.Intent
import android.os.Bundle
import java.security.MessageDigest
import kotlinx.coroutines.runBlocking
import org.json.JSONArray

/** Only run on a disposable emulator, from host/tests/rtc.cjs. */
class RTCProbe : Instrumentation() {
    private lateinit var args: Bundle

    override fun onCreate(arguments: Bundle) {
        args = arguments
        start()
    }

    override fun onStart() {
        val result = Bundle()
        try {
            val origin = args.getString("origin")!!
            check(Regex("http://127[.]0[.]0[.]1:[0-9]+/#rtc=[A-Za-z0-9_-]{43}").matches(origin))
            val activity = startActivitySync(
                Intent(targetContext, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            )
            val client = Client(origin, targetContext.getSharedPreferences("rtc-test", 0))
            try {
                runBlocking {
                    client.connect(activity, false, false, true) { code ->
                        sendStatus(1, Bundle().apply { putString("pair", code) })
                    }
                    val file = client.call(endpoint("download","path" to "rtc-sample.bin")).data
                    val hash = MessageDigest.getInstance("SHA-256").digest(file)
                    check(hash.joinToString("") { "%02x".format(it) } == args.getString("digest"))
                    val bytes = file.copyOf(1024*1024)
                    val spec = json("Path" to "", "Name" to "android.bin", "Size" to bytes.size)
                    val id = JSONArray(client.call("queue",JSONArray().put(spec)).text()).getString(0)
                    check(client.call("turn?id=$id").status == 200)
                    check(client.call("upload?id=$id&offset=0",bytes).status == 201)
                    check(client.call(endpoint("download","path" to "android.bin")).data.contentEquals(bytes))
                }
            } finally {
                client.close()
                runOnMainSync { activity.finish() }
            }
            result.putString("rtc","passed")
            finish(Activity.RESULT_OK,result)
        } catch (failure: Throwable) {
            result.putString("rtc",failure.stackTraceToString().take(2000))
            finish(Activity.RESULT_CANCELED,result)
        }
    }
}
