package compare

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
)

// 复制时限制原始输入大小，并对实际写入快照的字节计算摘要。
// limitErr 保留各格式原有的大小限制错误类别。
func copySnapshotInput(ctx context.Context, input io.Reader, filename string, limit int64, limitErr error) (int64, string, error) {
	output, err := os.OpenFile(filename, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return 0, "", err
	}
	defer output.Close()
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(output, hash), io.LimitReader(contextReader{Reader: input, err: ctx.Err}, limit+1))
	if err != nil {
		return 0, "", err
	}
	if n > limit {
		return 0, "", fmt.Errorf("%w: 超过输入字节限制", limitErr)
	}
	if err := output.Close(); err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(hash.Sum(nil)), ctx.Err()
}
