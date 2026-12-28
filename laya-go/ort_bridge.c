#include "ort_bridge.h"

#include <dlfcn.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "onnxruntime_c_api.h"

typedef const OrtApiBase* (*OrtGetApiBaseFn)(void);

struct LayaOrtEnv {
    void* dl_handle;
    const OrtApi* api;
    OrtEnv* env;
    char version[64];
};

struct LayaOrtSession {
    LayaOrtEnv* env_wrap;
    OrtSession* session;
    OrtMemoryInfo* mem_info;
};

static void set_err(char* err_buf, int err_buf_len, const char* msg) {
    if (!err_buf || err_buf_len <= 0) {
        return;
    }
    snprintf(err_buf, (size_t)err_buf_len, "%s", msg ? msg : "unknown error");
}

static int check_status(const OrtApi* api, OrtStatus* st, char* err_buf, int err_buf_len) {
    if (st == NULL) {
        return 0;
    }
    const char* msg = api->GetErrorMessage(st);
    set_err(err_buf, err_buf_len, msg);
    api->ReleaseStatus(st);
    return -1;
}

LayaOrtEnv* laya_ort_init(const char* so_path, int log_severity, char* err_buf, int err_buf_len) {
    if (!so_path || !so_path[0]) {
        set_err(err_buf, err_buf_len, "so_path is empty");
        return NULL;
    }

    void* handle = dlopen(so_path, RTLD_NOW | RTLD_GLOBAL);
    if (!handle) {
        const char* dlerr = dlerror();
        set_err(err_buf, err_buf_len, dlerr ? dlerr : "dlopen failed");
        return NULL;
    }

    OrtGetApiBaseFn get_base = (OrtGetApiBaseFn)dlsym(handle, "OrtGetApiBase");
    if (!get_base) {
        set_err(err_buf, err_buf_len, "dlsym(OrtGetApiBase) failed");
        dlclose(handle);
        return NULL;
    }

    const OrtApiBase* base = get_base();
    if (!base) {
        set_err(err_buf, err_buf_len, "OrtGetApiBase() returned NULL");
        dlclose(handle);
        return NULL;
    }

    const OrtApi* api = base->GetApi(ORT_API_VERSION);
    if (!api) {
        /* Fallback for older minor API if present; still keep minimum 17 */
        int try_ver = 20;
        if (ORT_API_VERSION < try_ver) {
            try_ver = ORT_API_VERSION;
        }
        for (int v = ORT_API_VERSION - 1; v >= 17 && !api; v--) {
            api = base->GetApi((uint32_t)v);
        }
    }
    if (!api) {
        set_err(err_buf, err_buf_len, "OrtApiBase->GetApi failed for compatible API version");
        dlclose(handle);
        return NULL;
    }

    OrtEnv* env = NULL;
    OrtLoggingLevel lvl = (OrtLoggingLevel)log_severity;
    if (check_status(api, api->CreateEnv(lvl, "laya-runner", &env), err_buf, err_buf_len) != 0) {
        dlclose(handle);
        return NULL;
    }

    LayaOrtEnv* out = (LayaOrtEnv*)calloc(1, sizeof(LayaOrtEnv));
    if (!out) {
        api->ReleaseEnv(env);
        dlclose(handle);
        set_err(err_buf, err_buf_len, "out of memory");
        return NULL;
    }
    out->dl_handle = handle;
    out->api = api;
    out->env = env;
    const char* ver = base->GetVersionString ? base->GetVersionString() : "unknown";
    snprintf(out->version, sizeof(out->version), "%s", ver ? ver : "unknown");
    return out;
}

void laya_ort_free_env(LayaOrtEnv* env) {
    if (!env) {
        return;
    }
    if (env->env && env->api) {
        env->api->ReleaseEnv(env->env);
    }
    if (env->dl_handle) {
        dlclose(env->dl_handle);
    }
    free(env);
}

const char* laya_ort_version(LayaOrtEnv* env) {
    return env ? env->version : "";
}

LayaOrtSession* laya_ort_session_create(
    LayaOrtEnv* env,
    const char* model_path,
    int intra_op_threads,
    int inter_op_threads,
    char* err_buf,
    int err_buf_len
) {
    if (!env || !model_path || !model_path[0]) {
        set_err(err_buf, err_buf_len, "invalid arguments to laya_ort_session_create");
        return NULL;
    }
    const OrtApi* api = env->api;
    OrtSessionOptions* opts = NULL;
    if (check_status(api, api->CreateSessionOptions(&opts), err_buf, err_buf_len) != 0) {
        return NULL;
    }

    if (intra_op_threads > 0) {
        if (check_status(api, api->SetIntraOpNumThreads(opts, intra_op_threads), err_buf, err_buf_len) != 0) {
            api->ReleaseSessionOptions(opts);
            return NULL;
        }
    }
    if (inter_op_threads > 0) {
        if (check_status(api, api->SetInterOpNumThreads(opts, inter_op_threads), err_buf, err_buf_len) != 0) {
            api->ReleaseSessionOptions(opts);
            return NULL;
        }
    }
    if (check_status(api, api->SetSessionExecutionMode(opts, ORT_SEQUENTIAL), err_buf, err_buf_len) != 0) {
        api->ReleaseSessionOptions(opts);
        return NULL;
    }
    if (check_status(api, api->SetSessionGraphOptimizationLevel(opts, ORT_ENABLE_ALL), err_buf, err_buf_len) != 0) {
        api->ReleaseSessionOptions(opts);
        return NULL;
    }

    /* Disable CPU mem arena / spinning contention across multi-worker processes when threads <= 2 */
    if (intra_op_threads <= 2) {
        OrtStatus* spin_st = api->AddSessionConfigEntry(opts, "session.intra_op.allow_spinning", "0");
        if (spin_st != NULL) {
            api->ReleaseStatus(spin_st);
        }
        OrtStatus* ispin_st = api->AddSessionConfigEntry(opts, "session.inter_op.allow_spinning", "0");
        if (ispin_st != NULL) {
            api->ReleaseStatus(ispin_st);
        }
    }

    OrtSession* session = NULL;
    if (check_status(api, api->CreateSession(env->env, model_path, opts, &session), err_buf, err_buf_len) != 0) {
        api->ReleaseSessionOptions(opts);
        return NULL;
    }
    api->ReleaseSessionOptions(opts);

    OrtMemoryInfo* mem_info = NULL;
    if (check_status(api, api->CreateCpuMemoryInfo(OrtArenaAllocator, OrtMemTypeDefault, &mem_info), err_buf, err_buf_len) != 0) {
        api->ReleaseSession(session);
        return NULL;
    }

    LayaOrtSession* out = (LayaOrtSession*)calloc(1, sizeof(LayaOrtSession));
    if (!out) {
        api->ReleaseMemoryInfo(mem_info);
        api->ReleaseSession(session);
        set_err(err_buf, err_buf_len, "out of memory");
        return NULL;
    }
    out->env_wrap = env;
    out->session = session;
    out->mem_info = mem_info;
    return out;
}

void laya_ort_session_free(LayaOrtSession* sess) {
    if (!sess) {
        return;
    }
    const OrtApi* api = sess->env_wrap ? sess->env_wrap->api : NULL;
    if (api) {
        if (sess->mem_info) {
            api->ReleaseMemoryInfo(sess->mem_info);
        }
        if (sess->session) {
            api->ReleaseSession(sess->session);
        }
    }
    free(sess);
}

int laya_ort_run(
    LayaOrtSession* sess,
    const int64_t* input_ids,
    const int64_t* attention_mask,
    int64_t seq_len,
    const int64_t* marker_pos,
    const uint8_t* marker_mask,
    int64_t num_markers,
    int64_t qtype,
    float* out_logits,
    float* out_act_logits,
    char* err_buf,
    int err_buf_len
) {
    if (!sess || !sess->env_wrap || !sess->session) {
        set_err(err_buf, err_buf_len, "session is NULL");
        return -1;
    }
    const OrtApi* api = sess->env_wrap->api;

    int64_t seq_shape[2] = {1, seq_len};
    int64_t m_shape[2] = {1, num_markers};
    int64_t q_shape[1] = {1};
    int64_t q_val[1] = {qtype};

    OrtValue* in_tensors[5] = {NULL, NULL, NULL, NULL, NULL};
    OrtValue* out_tensors[2] = {NULL, NULL};
    const char* in_names[5] = {"input_ids", "attention_mask", "marker_pos", "marker_mask", "qtype"};
    const char* out_names[2] = {"logits", "act_logits"};
    int rc = -1;

    if (check_status(api, api->CreateTensorWithDataAsOrtValue(
            sess->mem_info, (void*)input_ids, (size_t)seq_len * sizeof(int64_t),
            seq_shape, 2, ONNX_TENSOR_ELEMENT_DATA_TYPE_INT64, &in_tensors[0]),
            err_buf, err_buf_len) != 0) goto cleanup;

    if (check_status(api, api->CreateTensorWithDataAsOrtValue(
            sess->mem_info, (void*)attention_mask, (size_t)seq_len * sizeof(int64_t),
            seq_shape, 2, ONNX_TENSOR_ELEMENT_DATA_TYPE_INT64, &in_tensors[1]),
            err_buf, err_buf_len) != 0) goto cleanup;

    if (check_status(api, api->CreateTensorWithDataAsOrtValue(
            sess->mem_info, (void*)marker_pos, (size_t)num_markers * sizeof(int64_t),
            m_shape, 2, ONNX_TENSOR_ELEMENT_DATA_TYPE_INT64, &in_tensors[2]),
            err_buf, err_buf_len) != 0) goto cleanup;

    if (check_status(api, api->CreateTensorWithDataAsOrtValue(
            sess->mem_info, (void*)marker_mask, (size_t)num_markers * sizeof(uint8_t),
            m_shape, 2, ONNX_TENSOR_ELEMENT_DATA_TYPE_BOOL, &in_tensors[3]),
            err_buf, err_buf_len) != 0) goto cleanup;

    if (check_status(api, api->CreateTensorWithDataAsOrtValue(
            sess->mem_info, (void*)q_val, sizeof(int64_t),
            q_shape, 1, ONNX_TENSOR_ELEMENT_DATA_TYPE_INT64, &in_tensors[4]),
            err_buf, err_buf_len) != 0) goto cleanup;

    if (check_status(api, api->Run(
            sess->session, NULL, in_names, (const OrtValue* const*)in_tensors, 5,
            out_names, 2, out_tensors),
            err_buf, err_buf_len) != 0) goto cleanup;

    float* logits_ptr = NULL;
    float* act_ptr = NULL;
    if (check_status(api, api->GetTensorMutableData(out_tensors[0], (void**)&logits_ptr),
            err_buf, err_buf_len) != 0) goto cleanup;
    if (check_status(api, api->GetTensorMutableData(out_tensors[1], (void**)&act_ptr),
            err_buf, err_buf_len) != 0) goto cleanup;

    memcpy(out_logits, logits_ptr, (size_t)num_markers * sizeof(float));
    memcpy(out_act_logits, act_ptr, 2 * sizeof(float));
    rc = 0;

cleanup:
    for (int i = 0; i < 5; i++) {
        if (in_tensors[i]) api->ReleaseValue(in_tensors[i]);
    }
    for (int i = 0; i < 2; i++) {
        if (out_tensors[i]) api->ReleaseValue(out_tensors[i]);
    }
    return rc;
}
