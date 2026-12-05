#ifndef OFD_H
#define OFD_H

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

#define OFD_ABI_VERSION 1

enum ofd_status {
    OFD_OK = 0,
    OFD_INVALID_ARGUMENT = 1,
    OFD_PROCESSING_FAILED = 2,
    OFD_CANCELLED = 3,
    OFD_DEADLINE_EXCEEDED = 4,
    OFD_IO_ERROR = 5,
    OFD_INTERNAL_ERROR = 6,
    OFD_UNSUPPORTED = 7
};

/* 能力位只增加、不重新分配；未知位由调用方忽略。 */
#define OFD_CAP_CONVERTER UINT64_C(1)

/* 所有选项结构以 struct_size 和 abi_version 开头。
 * struct_size 必须初始化为 sizeof(对应结构)，abi_version 为 OFD_ABI_VERSION。
 * 同 ABI 版本允许传入更长的结构，库忽略未知尾部；结构过短时返回参数错误。
 * 后续扩展必须保留已发布的最小长度和字段偏移，并按长度判断新增字段是否存在。 */
typedef struct {
    uint32_t struct_size;
    uint32_t abi_version;
    uint64_t timeout_ms;
    uint64_t cancel_token;
} ofd_call_options;

/* 转换专用选项。page 从 1 开始，0 表示全部。
 * PNG/JPEG/WebP/SVG 的 page=0 输出图片 ZIP，正页码输出单张图片；TIFF 输出单个文件。
 * dpi 为 0 时使用 Go API 默认值 96。 */
typedef struct {
    uint32_t struct_size;
    uint32_t abi_version;
    int32_t page;
    double dpi;
} ofd_convert_options;

/* 两组配置均可独立传 NULL 使用默认值。
 * 通用调用选项中 timeout_ms 为 0 表示无超时，cancel_token 为 0 表示没有令牌。 */

/* 成功时 status 为 OFD_OK；失败时 data 为 NULL、len 为 0。
 * data 和 message 均归库所有，必须将整个结果交给 ofd_result_free，且只释放一次。
 * message 是 UTF-8 的 NUL 结尾字符串，分配失败时可为 NULL；
 * data 是二进制数据，不保证 NUL 结尾。 */
typedef struct {
    int32_t status;
    unsigned char *data;
    size_t len;
    char *message;
} ofd_result;

uint32_t ofd_abi_version(void);
uint64_t ofd_capabilities(void);
/* 返回 UTF-8 版本号，结果仍需 ofd_result_free。 */
ofd_result ofd_version(void);

/* 所有字符串使用 UTF-8 且以 NUL 结尾。from 可为 NULL 或空串以自动识别。
 * 输入、格式及选项只在同步调用期间借用；to 必须非空。
 * 所有指针必须有效；len 必须是 input 可读的实际字节数。
 * 不同调用可并发执行，库不会保留调用方指针。
 * PNG/JPEG/WebP/SVG 未选页时返回 ZIP（单页文档也如此）：条目按全局页序排列，
 * 命名为 page-000001.png 等，页码从 1 开始、至少六位，扩展名由输出格式决定。
 * ZIP 使用 Store，不含目录及其他条目；失败不返回部分 ZIP。 */
ofd_result ofd_convert(unsigned char *input, size_t len, char *from, char *to,
                       ofd_convert_options *options, ofd_call_options *call);

/* 同步转换并写入新文件。输出已存在时失败（包括输入本身及其链接）。
 * 转换在内存完成后创建输出；写入失败会清理本次创建的文件。
 * 成功时结果不携带数据。父目录须已存在。 */
ofd_result ofd_convert_file(char *input, char *output, char *from, char *to,
                            ofd_convert_options *options, ofd_call_options *call);
void ofd_result_free(ofd_result result);

/* 令牌可跨线程使用；取消后不可复位。0 表示创建失败。
 * free 同时取消在途任务；在途任务持有独立引用，可以安全结束。
 * 不得在新转换启动的同时释放它使用的令牌。重复 cancel/free 是空操作。 */
uint64_t ofd_cancel_new(void);
void ofd_cancel(uint64_t token);
void ofd_cancel_free(uint64_t token);

#ifdef __cplusplus
}
#endif
#endif
