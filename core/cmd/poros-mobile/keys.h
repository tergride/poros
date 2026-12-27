#pragma once
#include <jni.h>

int store_key(JNIEnv *env, jobject store, const char *name, const jbyte *key, jsize size);
int load_key(JNIEnv *env, jobject store, const char *name, jbyte *key, jsize size);
int vpn_protect(JavaVM *vm, jobject service, int fd);
int vpn_establish(JavaVM *vm, jobject service, const char *v4, int bits4, const char *v6, int bits6, int mtu);
void vpn_release(JNIEnv *env, jobject service);
