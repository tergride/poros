#include <stdlib.h>
#include <string.h>
#include "_cgo_export.h"

int store_key(JNIEnv *env, jobject store, const char *name, const jbyte *key, jsize size) {
    jclass cls = (*env)->GetObjectClass(env, store);
    if (!cls) return 0;
    jmethodID put = (*env)->GetMethodID(env, cls, "put", "(Ljava/lang/String;[B)Z");
    if (!put) return 0;
    jstring id = (*env)->NewStringUTF(env, name);
    if (!id) return 0;
    jbyteArray bytes = (*env)->NewByteArray(env, size);
    if (!bytes) return 0;
    (*env)->SetByteArrayRegion(env, bytes, 0, size, key);
    if ((*env)->ExceptionCheck(env)) return 0;
    jboolean ok = (*env)->CallBooleanMethod(env, store, put, id, bytes);
    return !(*env)->ExceptionCheck(env) && ok;
}

int load_key(JNIEnv *env, jobject store, const char *name, jbyte *key, jsize size) {
    jclass cls = (*env)->GetObjectClass(env, store);
    if (!cls) return 0;
    jmethodID get = (*env)->GetMethodID(env, cls, "get", "(Ljava/lang/String;)[B");
    if (!get) return 0;
    jstring id = (*env)->NewStringUTF(env, name);
    if (!id) return 0;
    jbyteArray bytes = (*env)->CallObjectMethod(env, store, get, id);
    if ((*env)->ExceptionCheck(env) || !bytes || (*env)->GetArrayLength(env, bytes) != size) return 0;
    (*env)->GetByteArrayRegion(env, bytes, 0, size, key);
    if ((*env)->ExceptionCheck(env)) return 0;
    jbyte zeros[32] = {0};
    if (size == sizeof(zeros)) (*env)->SetByteArrayRegion(env, bytes, 0, size, zeros);
    return !(*env)->ExceptionCheck(env);
}

JNIEXPORT jbyteArray JNICALL
Java_dev_tergride_poros_mobile_NativeCore_info(JNIEnv *env, jobject self, jstring dir, jobject store) {
    if (!dir || !store) return NULL;
    const char *path = (*env)->GetStringUTFChars(env, dir, NULL);
    if (!path) return NULL;
    char *result = poros_info(env, store, (char *)path);
    (*env)->ReleaseStringUTFChars(env, dir, path);
    jbyteArray bytes = NULL;
    if (!(*env)->ExceptionCheck(env)) {
        jsize size = (jsize)strlen(result);
        bytes = (*env)->NewByteArray(env, size);
        if (bytes) (*env)->SetByteArrayRegion(env, bytes, 0, size, (jbyte *)result);
    }
    free(result);
    return bytes;
}

JNIEXPORT jbyteArray JNICALL
Java_dev_tergride_poros_mobile_NativeCore_call(JNIEnv *env, jobject self, jbyteArray request) {
    if (!request) return NULL;
    jsize length = (*env)->GetArrayLength(env, request);
    if (!length || length > (48 << 20)) return NULL;
    jbyte *data = (*env)->GetByteArrayElements(env, request, NULL);
    if (!data) return NULL;
    char *result = poros_call(data, length);
    (*env)->ReleaseByteArrayElements(env, request, data, JNI_ABORT);
    jsize size = (jsize)strlen(result);
    jbyteArray bytes = (*env)->NewByteArray(env, size);
    if (bytes) (*env)->SetByteArrayRegion(env, bytes, 0, size, (jbyte *)result);
    free(result);
    return bytes;
}

JNIEXPORT jboolean JNICALL
Java_dev_tergride_poros_mobile_NativeCore_close(JNIEnv *env, jobject self) {
    return poros_close();
}
