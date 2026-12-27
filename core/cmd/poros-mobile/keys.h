#pragma once
#include <jni.h>

int store_key(JNIEnv *env, jobject store, const char *name, const jbyte *key, jsize size);
int load_key(JNIEnv *env, jobject store, const char *name, jbyte *key, jsize size);
