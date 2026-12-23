//go:build !windows

package swarm

import "os"

// setSparse chỉ cần trên Windows: ở hệ khác, ghi vào giữa một file mới không bắt
// ổ đĩa phải ghi số 0 cho phần ở trước.
func setSparse(*os.File, bool) {}
