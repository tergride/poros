#include <stdlib.h>
#include <net/if.h>
#include "_cgo_export.h"

// sing-box can invoke either callback from a Go worker without a JNI frame.
static JNIEnv *vpn_env(JavaVM *vm, int *attached) {
    JNIEnv *env = NULL;
    int status = (*vm)->GetEnv(vm, (void **)&env, JNI_VERSION_1_6);
    *attached = status == JNI_EDETACHED;
    if (*attached) status = (*vm)->AttachCurrentThread(vm, &env, NULL);
    if (status != JNI_OK) return NULL;
    if ((*env)->PushLocalFrame(env, 8) == JNI_OK) return env;
    (*env)->ExceptionClear(env);
    if (*attached) (*vm)->DetachCurrentThread(vm);
    return NULL;
}

static int vpn_result(JavaVM *vm, JNIEnv *env, int attached, int value, int failure) {
    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionClear(env);
        value = failure;
    }
    (*env)->PopLocalFrame(env, NULL);
    if (attached) (*vm)->DetachCurrentThread(vm);
    return value;
}

int vpn_protect(JavaVM *vm, jobject service, int fd) {
    int attached;
    JNIEnv *env = vpn_env(vm, &attached);
    if (!env) return 0;
    jclass cls = (*env)->GetObjectClass(env, service);
    jmethodID method = cls ? (*env)->GetMethodID(env, cls, "protect", "(I)Z") : NULL;
    int ok = method && (*env)->CallBooleanMethod(env, service, method, fd);
    return vpn_result(vm, env, attached, ok, 0);
}

int vpn_establish(JavaVM *vm, jobject service, const char *v4, int bits4, const char *v6, int bits6, int mtu) {
    int attached;
    JNIEnv *env = vpn_env(vm, &attached);
    if (!env) return -1;
    jclass cls = (*env)->GetObjectClass(env, service);
    jmethodID method = cls ? (*env)->GetMethodID(env, cls, "establishTunnel", "(Ljava/lang/String;ILjava/lang/String;II)I") : NULL;
    jstring a = method ? (*env)->NewStringUTF(env, v4) : NULL;
    jstring b = a ? (*env)->NewStringUTF(env, v6) : NULL;
    int fd = b ? (*env)->CallIntMethod(env, service, method, a, bits4, b, bits6, mtu) : -1;
    return vpn_result(vm, env, attached, fd, -1);
}

void vpn_release(JNIEnv *env, jobject service) {
    (*env)->DeleteGlobalRef(env, service);
}

JNIEXPORT jboolean JNICALL
Java_dev_tergride_poros_mobile_NativeCore_startVpn(JNIEnv *env, jobject self, jobject service, jboolean remote, jstring fixture, jstring approvedServer) {
    JavaVM *vm;
    if (!service || !fixture || !approvedServer || (*env)->GetJavaVM(env, &vm) != JNI_OK) return JNI_FALSE;
    const char *data = (*env)->GetStringUTFChars(env, fixture, NULL);
    if (!data) return JNI_FALSE;
    const char *approved = (*env)->GetStringUTFChars(env, approvedServer, NULL);
    jobject ref = approved ? (*env)->NewGlobalRef(env, service) : NULL;
    jboolean ok = ref && poros_start_vpn(vm, ref, remote, (char *)data, (char *)approved);
    if (approved) (*env)->ReleaseStringUTFChars(env, approvedServer, approved);
    (*env)->ReleaseStringUTFChars(env, fixture, data);
    if (!ok && ref) vpn_release(env, ref);
    return ok;
}

JNIEXPORT void JNICALL
Java_dev_tergride_poros_mobile_NativeCore_networkChanged(JNIEnv *env, jobject self, jstring name, jint mtu) {
    const char *value = (*env)->GetStringUTFChars(env, name, NULL);
    if (!value) return;
    poros_vpn_network((char *)value, value[0] ? (int)if_nametoindex(value) : 0, mtu);
    (*env)->ReleaseStringUTFChars(env, name, value);
}

JNIEXPORT void JNICALL
Java_dev_tergride_poros_mobile_NativeCore_stopVpn(JNIEnv *env, jobject self) {
    poros_stop_vpn(env);
}
