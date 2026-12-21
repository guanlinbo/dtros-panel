// Package protocol 放置面板导出与节点共用、无业务依赖的代理协议参数推导。
package protocol

import (
	"crypto/sha256"
	"fmt"
)

// VLESSUUID 由代理凭证确定性派生 VLESS 用户 UUID（版本 8，自定义布局），面板导出与节点配置使用同一结果。
func VLESSUUID(credential string) string {
	sum := sha256.Sum256([]byte("dtros-vless-v1:" + credential))
	b := sum[:16]
	b[6] = b[6]&0x0f | 0x80
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
