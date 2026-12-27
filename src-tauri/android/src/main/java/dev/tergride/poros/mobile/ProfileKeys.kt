package dev.tergride.poros.mobile

import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.AtomicFile
import java.io.File
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

internal class ProfileKeys(private val dir: File) {
    private val alias = "poros.profile.v1"

    private fun wrappingKey(create: Boolean): SecretKey {
        val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        val existing = store.getKey(alias, null)
        if (existing != null) return existing as SecretKey
        check(create && !store.containsAlias(alias))
        return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").run {
            init(KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256)
                .build())
            generateKey()
        }
    }

    private fun file(id: String): AtomicFile {
        require(id.matches(Regex("[a-f0-9]{64}")))
        return AtomicFile(File(dir, "key-$id"))
    }

    // Only the engine supplies IDs. A failed read must never create a new key.
    fun get(id: String): ByteArray? = try {
        val bytes = file(id).openRead().use {
            check(it.channel.size() == 60L)
            it.readBytes()
        }
        check(bytes.size == 60)
        Cipher.getInstance("AES/GCM/NoPadding").run {
            init(Cipher.DECRYPT_MODE, wrappingKey(false), GCMParameterSpec(128, bytes, 0, 12))
            updateAAD(id.toByteArray())
            doFinal(bytes, 12, bytes.size - 12)
        }
    } catch (_: Exception) {
        null
    }

    fun put(id: String, key: ByteArray): Boolean = try {
        require(key.size == 32)
        val file = file(id)
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, wrappingKey(true))
        cipher.updateAAD(id.toByteArray())
        val sealed = cipher.iv + cipher.doFinal(key)
        check(sealed.size == 60)
        val out = file.startWrite()
        try {
            out.write(sealed)
            file.finishWrite(out)
        } catch (e: Exception) {
            file.failWrite(out)
            throw e
        }
        true
    } catch (_: Exception) {
        false
    } finally {
        key.fill(0)
    }
}
