#ifndef LAYA_ORT_BRIDGE_H
#define LAYA_ORT_BRIDGE_H

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef struct LayaOrtEnv LayaOrtEnv;
typedef struct LayaOrtSession LayaOrtSession;

/* Load libonnxruntime.so dynamically via dlopen and initialize OrtEnv. */
LayaOrtEnv* laya_ort_init(const char* so_path, int log_severity, char* err_buf, int err_buf_len);
void laya_ort_free_env(LayaOrtEnv* env);
const char* laya_ort_version(LayaOrtEnv* env);

/* Create an InferenceSession with CPUExecutionProvider, ORT_ENABLE_ALL, and explicit thread counts. */
LayaOrtSession* laya_ort_session_create(
    LayaOrtEnv* env,
    const char* model_path,
    int intra_op_threads,
    int inter_op_threads,
    char* err_buf,
    int err_buf_len
);
void laya_ort_session_free(LayaOrtSession* sess);

/* Run one Laya decision forward pass (batch=1, seq_len=L, markers=K).
 * Returns 0 on success, non-zero on failure (writes error into err_buf).
 * Outputs:
 *   out_logits: float[K]
 *   out_act_logits: float[2]
 */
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
);

#ifdef __cplusplus
}
#endif

#endif /* LAYA_ORT_BRIDGE_H */
