package org.minicloud.android

import java.io.IOException
import okhttp3.Interceptor
import okhttp3.Protocol
import okhttp3.Response
import okhttp3.ResponseBody.Companion.asResponseBody
import okio.Buffer
import okio.Source
import okio.Timeout
import okio.buffer
import org.json.JSONObject

// This application interceptor never calls proceed. Neither signed file paths nor
// file data may reach the HTTPS signaling origin, even when ICE fails.
internal class WebRTC(private val peer: protocol.Peer) : Interceptor {
    override fun intercept(chain: Interceptor.Chain): Response {
        val request = chain.request()
        val url = request.url
        val path = url.encodedPath + (url.encodedQuery?.let { "?$it" } ?: "")
        val payload = Buffer().also { request.body?.writeTo(it) }.readByteArray()
        val stream = try {
            peer.fetch(path, request.method, request.header("Authorization").orEmpty(),
                request.header("Range").orEmpty(), payload)
        } catch (e: Exception) {
            throw IOException("WebRTC 연결에 실패했습니다. Mac 상태와 네트워크를 확인하세요.", e)
        }
        try {
            val headers = JSONObject(stream.headers())
            val response = Response.Builder()
                .request(request)
                .code(stream.status().toInt())
                .protocol(Protocol.HTTP_1_1)
                .message("WebRTC")
            for (key in headers.keys()) response.header(key, headers.getString(key))
            val source = object : Source {
                private val pending = Buffer()
                private var done = false
                override fun read(sink: Buffer, byteCount: Long): Long {
                    if (byteCount == 0L) return 0L
                    if (done) return -1L
                    if (chain.call().isCanceled()) throw IOException("전송을 취소했습니다.")
                    if (pending.exhausted()) {
                        val chunk = try { stream.next() } catch (e: Exception) {
                            throw IOException("WebRTC 전송이 중단되었습니다.", e)
                        }
                        if (chunk == null || chunk.isEmpty()) {
                            done = true
                            return -1L
                        }
                        pending.write(chunk)
                    }
                    return pending.read(sink, byteCount)
                }
                override fun timeout() = Timeout.NONE
                override fun close() = stream.close()
            }
            return response.body(source.buffer().asResponseBody()).build()
        } catch (e: Exception) {
            stream.close()
            throw IOException("WebRTC 응답 오류", e)
        }
    }
}
